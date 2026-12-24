package sdlcaudit

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// bundleInfo is the first entry of every bundle.
type bundleInfo struct {
	Task      string    `json:"task"` // "" for the base bundle
	RunID     string    `json:"run_id"`
	WrittenAt time.Time `json:"written_at"`
	Part      int       `json:"part"`
	Parts     int       `json:"parts"`
	LeftOut   []string  `json:"left_out,omitempty"` // files too large to attach
}

const (
	bundleInfoFile = "bundle.json"
	restoredFile   = ".restored.json" // path -> hash of what this run started from
)

// maxBundleBytes keeps an attachment under the 100 MiB upload limit. Tests lower it.
var maxBundleBytes int64 = 90 << 20

// notBundled are folders a task can rebuild: source trees come from the repositories.
var notBundled = []string{"src", "clone", "tools"}

func (r *Run) files() (map[string]string, error) {
	out := map[string]string{}
	skip := notBundled
	if r.hasForms() {
		skip = append(slices.Clone(skip), "pack") // compiled again from forms/
	}
	err := filepath.WalkDir(r.Dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(r.Dir, p)
		if err != nil {
			return err
		}
		if e.IsDir() {
			if slices.Contains(skip, rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || rel == restoredFile || strings.HasSuffix(rel, ".tmp") || rel == bundleInfoFile {
			return nil
		}
		out[filepath.ToSlash(rel)], err = fileSHA(p)
		return err
	})
	return out, err
}

func (r *Run) markRestored() error {
	files, err := r.files()
	if err != nil {
		return err
	}
	return writeJSON(r.path(restoredFile), files)
}

// WriteBase packs everything the later tasks start from and returns the files to attach.
func (r *Run) WriteBase(outDir string) ([]string, error) {
	files, err := r.files()
	if err != nil {
		return nil, err
	}
	paths, err := r.writeBundle("", outDir, files)
	if err != nil {
		return nil, err
	}
	return paths, r.markRestored()
}

// WriteTask packs only what this task wrote or changed.
func (r *Run) WriteTask(task, outDir string) ([]string, error) {
	if task == "" || strings.ContainsAny(task, `/\ .`) {
		return nil, fmt.Errorf("task name %q must be a plain key such as code or final_test", task)
	}
	files, err := r.files()
	if err != nil {
		return nil, err
	}
	before := map[string]string{}
	if err := readJSON(r.path(restoredFile), &before); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for f, sum := range files {
		if before[f] == sum {
			delete(files, f)
		}
	}
	return r.writeBundle(task, outDir, files)
}

func (r *Run) writeBundle(task, outDir string, files map[string]string) ([]string, error) {
	info := bundleInfo{Task: task, RunID: r.State.RunID, WrittenAt: time.Now().UTC()}
	parts := [][]string{nil}
	var size int64
	for _, f := range slices.Sorted(func(yield func(string) bool) {
		for f := range files {
			if !yield(f) {
				return
			}
		}
	}) {
		st, err := os.Stat(r.path(f))
		if err != nil {
			return nil, err
		}
		if st.Size() > maxBundleBytes {
			info.LeftOut = append(info.LeftOut, f)
			continue
		}
		if size+st.Size() > maxBundleBytes {
			parts = append(parts, nil)
			size = 0
		}
		size += st.Size()
		parts[len(parts)-1] = append(parts[len(parts)-1], f)
	}
	info.Parts = len(parts)
	name := "audit-base"
	if task != "" {
		name = "audit-" + task
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	var out []string
	for i, part := range parts {
		info.Part = i + 1
		file := filepath.Join(outDir, name+".tar.gz")
		if i > 0 {
			file = filepath.Join(outDir, fmt.Sprintf("%s.%d.tar.gz", name, i+1))
		}
		if err := r.writeTar(file, info, part); err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, nil
}

func (r *Run) writeTar(file string, info bundleInfo, names []string) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	head, err := marshal(info)
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: bundleInfoFile, Mode: 0o644, Size: int64(len(head))}); err != nil {
		return err
	}
	if _, err := tw.Write(head); err != nil {
		return err
	}
	for _, n := range names {
		raw, err := os.ReadFile(r.path(n))
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(raw))}); err != nil {
			return err
		}
		if _, err := tw.Write(raw); err != nil {
			return err
		}
	}
	return errors.Join(tw.Close(), gz.Close())
}

// IsBundle reports whether an attachment name is a bundle of an audit.
func IsBundle(name string) bool {
	return strings.HasPrefix(name, "audit-") && strings.HasSuffix(name, ".tar.gz") && name != PackArchive
}

// PackArchive is the attachment that holds an approved form pack.
const PackArchive = "audit-pack.tar.gz"

// Restore puts a run together from its bundles and exports the pinned source trees from
// repos. Of two bundles of one task the newer one counts. Without repos the run has no code.
func Restore(files []string, repos map[string]string, dir string) (*Run, error) {
	type bundle struct {
		info  bundleInfo
		file  string
		order int
	}
	newest := map[string]bundleInfo{}
	var all []bundle
	for i, f := range files {
		info, err := readBundleInfo(f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
		all = append(all, bundle{info, f, i})
		if old, ok := newest[info.Task]; !ok || !info.WrittenAt.Before(old.WrittenAt) {
			newest[info.Task] = info
		}
	}
	base, ok := newest[""]
	if !ok {
		return nil, errors.New("the base bundle audit-base.tar.gz is not among the files")
	}
	all = slices.DeleteFunc(all, func(b bundle) bool {
		return b.info.RunID != base.RunID || !b.info.WrittenAt.Equal(newest[b.info.Task].WrittenAt)
	})
	slices.SortStableFunc(all, func(a, b bundle) int {
		if (a.info.Task == "") != (b.info.Task == "") {
			if a.info.Task == "" {
				return -1
			}
			return 1
		}
		return cmp.Or(a.info.WrittenAt.Compare(b.info.WrittenAt), cmp.Compare(a.order, b.order))
	})
	for _, b := range all {
		if err := extract(b.file, dir); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(b.file), err)
		}
	}
	r, err := OpenRun(dir)
	if err != nil {
		return nil, err
	}
	if r.hasForms() {
		if _, err := r.CompileForms(); err != nil {
			return nil, err
		}
	}
	if len(repos) > 0 {
		if err := r.exportSources(repos); err != nil {
			return nil, err
		}
	}
	return r, r.markRestored()
}

func (r *Run) exportSources(repos map[string]string) error {
	for i, s := range r.State.Sources {
		path, ok := repos[s.Name]
		if !ok && len(repos) == 1 && len(r.State.Sources) == 1 {
			for _, p := range repos {
				path, ok = p, true
			}
		}
		if !ok {
			return fmt.Errorf("source %s of the audit has no --repo", s.Name)
		}
		for which, sha := range map[string]string{"target": s.TargetSHA, "baseline": s.BaselineSHA} {
			dst := r.SourceDir(s.Name, which)
			switch {
			case sha == "":
			case strings.HasPrefix(sha, "dir:"):
				got, err := copyTree(path, dst)
				if err != nil {
					return err
				}
				if got != sha {
					return fmt.Errorf("source %s changed since the audit started", s.Name)
				}
			default:
				if _, ok := resolve(path, sha); !ok {
					return fmt.Errorf("source %s: %s does not have commit %s of the audit", s.Name, path, sha)
				}
				if err := exportTree(path, sha, dst); err != nil {
					return err
				}
			}
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if r.State.Sources[i].Path != abs && isGit(abs) {
			r.State.Sources[i].Path, r.State.Sources[i].Dirty = abs, changedPaths(abs)
		}
	}
	return nil
}

func openBundle(file string) (*tar.Reader, io.Closer, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return tar.NewReader(gz), f, nil
}

func readBundleInfo(file string) (bundleInfo, error) {
	var info bundleInfo
	tr, c, err := openBundle(file)
	if err != nil {
		return info, err
	}
	defer c.Close()
	h, err := tr.Next()
	if err != nil || h.Name != bundleInfoFile {
		return info, errors.New("not an audit bundle")
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 1<<20))
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(raw, &info)
}

// extract unpacks one bundle. Lines of a .jsonl file that another task also wrote are
// joined; any other file is replaced.
func extract(file, dir string) error {
	tr, c, err := openBundle(file)
	if err != nil {
		return err
	}
	defer c.Close()
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Name == bundleInfoFile {
			continue
		}
		if h.Typeflag != tar.TypeReg || !filepath.IsLocal(h.Name) {
			return fmt.Errorf("refusing entry %q", h.Name)
		}
		if total += h.Size; total > 2<<30 {
			return errors.New("the bundle unpacks to more than 2 GiB")
		}
		raw, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, h.Name)
		if strings.HasSuffix(h.Name, ".jsonl") {
			if old, err := os.ReadFile(dst); err == nil {
				raw = joinLines(old, raw)
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			return err
		}
	}
}

func joinLines(a, b []byte) []byte {
	seen := map[string]bool{}
	var out strings.Builder
	for _, raw := range [][]byte{a, b} {
		for line := range strings.Lines(string(raw)) {
			line = strings.TrimRight(line, "\n")
			if line == "" || seen[line] {
				continue
			}
			seen[line] = true
			out.WriteString(line + "\n")
		}
	}
	return []byte(out.String())
}
