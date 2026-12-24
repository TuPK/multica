package sdlcaudit

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Source is one repository or folder under audit, pinned to commits.
type Source struct {
	Name        string   `json:"name"`
	Path        string   `json:"path,omitempty"`       // on the machine that ran init
	TargetSHA   string   `json:"target_sha,omitempty"` // a commit, or "dir:<hash>" for a folder without git
	BaselineSHA string   `json:"baseline_sha,omitempty"`
	Dirty       []string `json:"dirty,omitempty"` // paths that were already uncommitted, so not audited
}

type InheritedItem struct {
	RunID  string `json:"run_id"`
	Date   string `json:"date"`
	Status string `json:"status"`
}

// Reasons to stop at intake. They are the only ones (spec 5.2).
const (
	StopNoInput       = "no_input"
	StopUnreachable   = "source_unreachable"
	StopSingleMachine = "single_machine_source"
	StopModelsDenied  = "external_models_denied"
)

// State is state.json: what every task of one audit agrees on.
type State struct {
	Version         int                      `json:"version"`
	RunID           string                   `json:"run_id"`
	Seed            int64                    `json:"seed"`
	Date            string                   `json:"date"`
	Sources         []Source                 `json:"sources"`
	Provisional     bool                     `json:"provisional"`
	Assumptions     []string                 `json:"assumptions"` // "<key>: <sentence>"
	Profile         Profile                  `json:"profile"`
	BaselineVersion string                   `json:"baseline_version,omitempty"`
	TargetVersion   string                   `json:"target_version,omitempty"`
	ChangeLevel     string                   `json:"change_level"`
	Round           int                      `json:"round"`
	Inherited       map[string]InheritedItem `json:"inherited,omitempty"`
	PackID          string                   `json:"pack_id,omitempty"`
	Pack            *PackState               `json:"pack,omitempty"`
	Stop            string                   `json:"stop,omitempty"`
}

// HasBaseline reports whether there is an older version of the code to compare with.
func (s State) HasBaseline() bool {
	return slices.ContainsFunc(s.Sources, func(s Source) bool { return s.BaselineSHA != "" })
}

// Run is one audit on disk.
type Run struct {
	Dir      string
	State    State
	Criteria Criteria

	cache struct { // of files this process read; writeDocuments empties it
		docs  map[string][]Document
		facts map[string]DocFacts
		trace *Trace
	}
}

const stateFile = "state.json"

// OpenRun loads the run in dir.
func OpenRun(dir string) (*Run, error) {
	r := &Run{Dir: dir}
	if err := readJSON(filepath.Join(dir, stateFile), &r.State); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s holds no audit; run `delegora audit init` or `delegora audit restore`", dir)
		}
		return nil, err
	}
	return r, r.loadCriteria()
}

func (r *Run) loadCriteria() error {
	pack := r.path("pack")
	if _, err := os.Stat(pack); err != nil {
		pack = ""
	}
	c, err := LoadCriteria(pack)
	if err != nil {
		return err
	}
	r.Criteria = c
	return r.Criteria.sectionsFromTemplates()
}

// Forms are the organisation's forms of this run.
func (r *Run) Forms() (*Pack, error) {
	if !r.hasForms() {
		return nil, errors.New("this audit has no forms of the organisation; give them to `delegora audit init --forms` or name their folder in criteria.path")
	}
	return openPack(r.path(formsFolder))
}

const formsFolder = "forms"

func (r *Run) hasForms() bool {
	_, err := os.Stat(r.path(formsFolder, packFile))
	return err == nil
}

// CompileForms turns the forms and the decisions about them into the criteria of the run.
func (r *Run) CompileForms() (CompileReport, error) {
	p, err := r.Forms()
	if err != nil {
		return CompileReport{}, err
	}
	rep, err := p.Compile(r.path("pack"))
	if err != nil {
		return rep, err
	}
	return rep, r.loadCriteria()
}

func (r *Run) pinForms(o InitOptions, folder string) error {
	scratch, err := os.MkdirTemp("", "audit-forms")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	src := PackSources{Folder: folder, Latest: o.Packs, Name: r.State.Profile.Criteria.pack(), Date: r.State.Date, Dir: r.path(formsFolder), Scratch: scratch}
	if len(o.Forms) > 0 {
		src.Forms = filepath.Join(scratch, "attached")
		if err := CollectForms(o.Forms, src.Forms); err != nil {
			return err
		}
	}
	p, st, err := ResolvePack(src)
	for _, note := range st.Notes {
		r.assume("criteria", "%s", note)
	}
	if err != nil || p == nil {
		return err
	}
	r.State.PackID, r.State.Pack = p.ID, &st
	rep, err := r.CompileForms()
	if err != nil {
		return err
	}
	for _, f := range p.Files {
		if newer := p.file(f.SupersededBy); newer != nil {
			r.assume("criteria", "biểu mẫu %s được coi là bản cũ của %s", f.File, newer.File)
		}
	}
	for _, x := range rep.Problems {
		if !x.Warning {
			r.assume("criteria", "biểu mẫu %s chưa điền tự động được, dùng mẫu mặc định và gửi kèm bản trống", p.file(x.File).File)
		}
	}
	return nil
}

func (r *Run) path(parts ...string) string {
	return filepath.Join(append([]string{r.Dir}, parts...)...)
}

// Save writes state.json.
func (r *Run) Save() error { return writeJSON(r.path(stateFile), r.State) }

func (r *Run) assume(key, format string, args ...any) {
	line := key + ": " + fmt.Sprintf(format, args...)
	if !slices.Contains(r.State.Assumptions, line) {
		r.State.Assumptions = append(r.State.Assumptions, line)
	}
}

// SourceDir is the exported tree of a source; which is "target" or "baseline".
func (r *Run) SourceDir(name, which string) string { return r.path("src", name, which) }

// Documents returns the dossier as ingest stored it.
func (r *Run) Documents() ([]Document, error) { return r.readDocuments("docs") }

// BaselineDocuments returns the older dossier, or nothing when there is none.
func (r *Run) BaselineDocuments() ([]Document, error) { return r.readDocuments("docs-baseline") }

func (r *Run) readDocuments(folder string) ([]Document, error) {
	if docs, ok := r.cache.docs[folder]; ok {
		return slices.Clone(docs), nil
	}
	files, err := filepath.Glob(r.path(folder, "*.json"))
	if err != nil {
		return nil, err
	}
	out := make([]Document, len(files))
	for i, f := range files {
		if err := readJSON(f, &out[i]); err != nil {
			return nil, err
		}
	}
	if r.cache.docs == nil {
		r.cache.docs = map[string][]Document{}
	}
	r.cache.docs[folder] = out
	return slices.Clone(out), nil
}

func (r *Run) writeDocuments(folder string, docs []Document) error {
	r.cache.docs, r.cache.facts, r.cache.trace = nil, nil, nil
	if err := os.RemoveAll(r.path(folder)); err != nil {
		return err
	}
	for i, d := range docs {
		if err := writeJSON(r.path(folder, fmt.Sprintf("%04d.json", i+1)), d); err != nil {
			return err
		}
	}
	return nil
}

// Inventory returns the stored inventory of "target" or "baseline"; ok is false when that
// version was not inventoried.
func (r *Run) Inventory(which string) (inv Inventory, ok bool, err error) {
	err = readJSON(r.path("inventory-"+which+".json"), &inv)
	if errors.Is(err, fs.ErrNotExist) {
		return inv, false, nil
	}
	return inv, err == nil, err
}

// BuildInventories reads the exported trees of every source and stores the result.
func (r *Run) BuildInventories() (map[string]Inventory, error) {
	out := map[string]Inventory{}
	for _, which := range []string{"target", "baseline"} {
		all := Inventory{Items: []Item{}, Coverage: Coverage{ByLanguage: map[string][2]int{}}}
		found := false
		for _, s := range r.State.Sources {
			dir := r.SourceDir(s.Name, which)
			if _, err := os.Stat(dir); err != nil {
				continue
			}
			found = true
			inv, err := BuildInventory(dir)
			if err != nil {
				return nil, err
			}
			all.add(inv, s, which, len(r.State.Sources) > 1)
		}
		if !found {
			continue
		}
		out[which] = all
		if err := writeJSON(r.path("inventory-"+which+".json"), all); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Diff is diff.json: what changed between the two pinned versions.
type Diff struct {
	ChangeLevel string        `json:"change_level"`
	Code        InventoryDiff `json:"code"`
	Documents   DocDiff       `json:"documents"`
	Reason      string        `json:"reason,omitempty"` // why a part could not be compared
}

// Diff compares the inventories and the dossiers. Nothing to compare with is a reason, not
// an error.
func (r *Run) Diff() (Diff, error) {
	d := Diff{ChangeLevel: r.State.ChangeLevel, Code: InventoryDiff{Added: []Item{}, Removed: []Item{}, Changed: []ItemChange{}}, Documents: DocDiff{Added: []DocRef{}, Removed: []DocRef{}, Changed: []DocRef{}}}
	target, ok, err := r.Inventory("target")
	if err != nil {
		return d, err
	}
	if !ok && len(r.State.Sources) > 0 {
		return d, errors.New("run `delegora audit inventory` first")
	}
	var reasons []string
	base, ok, err := r.Inventory("baseline")
	if err != nil {
		return d, err
	}
	if ok {
		d.Code = DiffInventories(base, target)
	} else {
		reasons = append(reasons, "there is no baseline version of the code")
	}
	docs, err := r.Documents()
	if err != nil {
		return d, err
	}
	old, err := r.BaselineDocuments()
	if err != nil {
		return d, err
	}
	if len(old) > 0 {
		d.Documents = DiffDocuments(old, docs)
	} else {
		reasons = append(reasons, "there is no older dossier")
	}
	d.Reason = strings.Join(reasons, "; ")
	return d, writeJSON(r.path("diff.json"), d)
}

func (all *Inventory) add(inv Inventory, s Source, which string, several bool) {
	sha := s.TargetSHA
	if which == "baseline" {
		sha = s.BaselineSHA
	}
	all.SHA = strings.TrimPrefix(all.SHA+" "+sha, " ")
	for i := range inv.Items {
		if several {
			inv.Items[i].Source = s.Name
		}
	}
	for _, h := range inv.Secrets {
		if several {
			h.File = s.Name + "/" + h.File
		}
		all.Secrets = append(all.Secrets, h)
	}
	all.Items = append(all.Items, inv.Items...)
	all.Skipped = append(all.Skipped, inv.Skipped...)
	all.Coverage.Files += inv.Coverage.Files
	all.Coverage.Understood += inv.Coverage.Understood
	for lang, n := range inv.Coverage.ByLanguage {
		m := all.Coverage.ByLanguage[lang]
		all.Coverage.ByLanguage[lang] = [2]int{m[0] + n[0], m[1] + n[1]}
	}
}

// SnapshotManifest lists the files of a read-only copy with their hashes. The daemon
// writes it beside the copy.
type SnapshotManifest struct {
	Tree   string            `json:"tree"`             // the copy, relative to the manifest
	Folder string            `json:"folder,omitempty"` // the project's folder inside the tree
	Head   string            `json:"head,omitempty"`   // the copied commit; empty when the folder is not in git
	Files  map[string]string `json:"files"`
	Remote bool              `json:"remote"` // the original has a git remote, so other machines can fetch it
	// Uncommitted are changes in the original that the copy does not have. Unreadable are
	// parts of it that the copy could not take. Both lists are cut when they are long.
	Uncommitted []string `json:"uncommitted,omitempty"`
	Unreadable  []string `json:"unreadable,omitempty"`
}

// SnapshotRemote reports whether the copied source can be fetched on another machine.
func SnapshotRemote(manifestPath string) (bool, error) {
	var m SnapshotManifest
	err := readJSON(manifestPath, &m)
	return m.Remote, err
}

// CheckSourceUntouched returns the source paths that changed since the copy was made or,
// without a manifest, since init.
func (r *Run) CheckSourceUntouched(manifestPath string) ([]string, error) {
	changed := []string{}
	if manifestPath != "" {
		var m SnapshotManifest
		if err := readJSON(manifestPath, &m); err != nil {
			return nil, err
		}
		tree := filepath.Join(filepath.Dir(manifestPath), m.Tree)
		seen := map[string]bool{}
		err := filepath.WalkDir(tree, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() && e.Name() == ".git" {
				return filepath.SkipDir
			}
			if !e.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(tree, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			seen[rel] = true
			sum, err := fileSHA(p)
			if err != nil {
				return err
			}
			if m.Files[rel] != sum {
				changed = append(changed, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for rel := range m.Files {
			if !seen[rel] {
				changed = append(changed, rel)
			}
		}
		slices.Sort(changed)
		return changed, nil
	}
	for _, s := range r.State.Sources {
		if s.Path == "" || !isGit(s.Path) {
			continue
		}
		for _, p := range changedPaths(s.Path) {
			if !slices.Contains(s.Dirty, p) {
				changed = append(changed, s.Name+"/"+p)
			}
		}
	}
	return changed, nil
}

func readJSON(file string, into any) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func writeJSON(file string, v any) error {
	raw, err := marshal(v)
	if err != nil {
		return err
	}
	return writeFile(file, raw)
}

// writeFile never leaves half a file behind.
func writeFile(file string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// marshal keeps <, > and & readable, because people and agents read these files.
func marshal(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func marshalLine(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return []byte(b.String()), err
}

// appendJSONL adds one line in a single write, so parallel commands do not mix lines.
func appendJSONL(file string, values ...any) error {
	var b strings.Builder
	for _, v := range values {
		raw, err := marshalLine(v)
		if err != nil {
			return err
		}
		b.Write(raw)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// readJSONL reads every line of every file that matches the pattern, in file-name order.
func readJSONL[T any](pattern string) ([]T, error) {
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 16<<20)
		for n := 1; sc.Scan(); n++ {
			if strings.TrimSpace(sc.Text()) == "" {
				continue
			}
			var v T
			if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
				f.Close()
				return nil, fmt.Errorf("%s line %d: %w", file, n, err)
			}
			out = append(out, v)
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
