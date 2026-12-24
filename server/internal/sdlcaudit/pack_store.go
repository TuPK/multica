package sdlcaudit

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const previousPack = "previous.json"

func filepathOf(slash string) string { return filepath.FromSlash(slash) }

// PackSources are the places forms can come from.
type PackSources struct {
	Forms   string   // new or changed files; what is not there stays as it was
	Folder  string   // the complete set
	Latest  []string // archives of approved packs, newest first
	Name    string
	Date    string
	Dir     string // where the pack is written
	Scratch string // for unpacking; removed by the caller
}

// PackState is what the lead needs to know about the forms of an audit.
type PackState struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Previous  string   `json:"previous,omitempty"`
	Changed   bool     `json:"changed"` // someone has to look at the forms
	OpenSlots int      `json:"open_slots"`
	Parts     int      `json:"parts"`
	Only      bool     `json:"only"` // forms were given and nothing to audit
	Notes     []string `json:"notes,omitempty"`
}

// ResolvePack puts the forms of an audit together: the files attached to the request over
// the folder of the profile over the newest approved pack. It returns nil without any.
func ResolvePack(o PackSources) (*Pack, PackState, error) {
	st := PackState{Name: o.Name}
	var latest *Pack
	for i, archive := range o.Latest {
		p, err := openArchive(archive, filepath.Join(o.Scratch, fmt.Sprintf("latest-%d", i)))
		if err == nil {
			latest = p
			break
		}
		st.Notes = append(st.Notes, fmt.Sprintf("gói biểu mẫu đã lưu bị hỏng nên không dùng (%v)", err))
	}
	if o.Forms == "" && o.Folder == "" && latest == nil {
		return nil, st, nil
	}
	base := latest
	step := func(from string, whole bool, dir string) error {
		p, err := buildPack(base, from, whole, dir)
		if err != nil {
			return err
		}
		if err := p.takeOverrides(base, from, whole); err != nil {
			return err
		}
		base = p
		return nil
	}
	var err error
	switch {
	case o.Folder != "" && o.Forms != "":
		if err = step(o.Folder, true, filepath.Join(o.Scratch, "folder")); err == nil {
			err = step(o.Forms, false, o.Dir)
		}
	case o.Folder != "":
		err = step(o.Folder, true, o.Dir)
	case o.Forms != "":
		err = step(o.Forms, false, o.Dir)
	default:
		err = step(latest.path(originalsFolder), true, o.Dir)
		if err == nil {
			err = base.takeOverrides(latest, latest.Dir, true)
		}
	}
	if err != nil {
		return nil, st, err
	}
	p := base
	p.Name, p.Date, p.Previous = o.Name, o.Date, ""
	if len(p.Files) == 0 {
		return nil, st, errors.New("there is no Word, Excel or PDF file among the forms")
	}
	for i := range p.Files {
		if p.Files[i].Since == "" {
			p.Files[i].Since = o.Date
		}
	}
	if p.ID, err = p.sum(); err != nil {
		return nil, st, err
	}
	overridden := false
	if latest != nil {
		p.Previous = latest.ID
		if err := writeJSON(p.path(previousPack), latest); err != nil {
			return nil, st, err
		}
		a, _ := os.ReadFile(p.path(overridesFile))
		b, _ := os.ReadFile(latest.path(overridesFile))
		overridden = string(a) != string(b)
	}
	if err := p.save(); err != nil {
		return nil, st, err
	}
	if p, err = openPack(p.Dir); err != nil {
		return nil, st, err
	}
	s := p.Status()
	st.ID, st.Previous, st.OpenSlots, st.Parts = p.ID, p.Previous, s.OpenSlots, s.Parts
	st.Changed = latest == nil || overridden || s.Open > 0 || len(changedFiles(latest, p)) > 0
	return p, st, nil
}

// takeOverrides copies overrides.yaml from beside the files, or keeps the one before.
func (p *Pack) takeOverrides(prev *Pack, from string, whole bool) error {
	places := []string{filepath.Join(from, overridesFile)}
	if prev != nil && !whole {
		places = append(places, prev.path(overridesFile))
	}
	for _, file := range places {
		if _, err := os.Stat(file); err == nil {
			_, err := copyFile(file, p.path(overridesFile))
			return err
		}
	}
	return nil
}

// sum identifies a set of forms by the bytes of its files, what a person wrote about them
// and the meanings the tool knows.
func (p *Pack) sum() (string, error) {
	var parts []string
	for _, f := range p.Files {
		parts = append(parts, f.SHA256)
	}
	slices.Sort(parts)
	raw, err := os.ReadFile(p.path(overridesFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s", strings.Join(parts, " "), raw, vocabulary().Version)
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// before is the approved pack this one was built on, without its files.
func (p *Pack) before() (*Pack, error) {
	prev := &Pack{}
	err := readJSON(p.path(previousPack), prev)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return prev, err
}

// approve settles the pack: guesses stand, and a place nobody could explain stays empty
// until the tool knows more meanings.
func (p *Pack) approve() {
	version := vocabulary().Version
	for i := range p.Files {
		f := &p.Files[i]
		for n := range f.Bindings {
			if s := f.Bindings[n].State; s == "guess" || s == "reworded" {
				f.Bindings[n].State = "ok"
			}
		}
		for _, s := range f.Slots {
			if f.open(s, version) {
				f.Left = append(f.Left, s.ID+"@"+version)
			}
		}
		f.New, f.State = nil, "ok"
	}
}

// Publish writes the pack as an approved one into outDir. The run keeps its own state.
func (r *Run) PublishForms(outDir string) (file string, p *Pack, err error) {
	if p, err = r.Forms(); err != nil {
		return "", nil, err
	}
	p.approve()
	files := map[string][]byte{}
	if files[packFile], err = marshal(p); err != nil {
		return "", nil, err
	}
	add := func(name string) error {
		raw, err := os.ReadFile(p.path(filepathOf(name)))
		files[name] = raw
		return err
	}
	for _, f := range p.Files {
		if err := add(path.Join(originalsFolder, f.File)); err != nil {
			return "", nil, err
		}
		if f.Source != "" && !hasKey(files, f.Source) {
			if err := add(f.Source); err != nil {
				return "", nil, err
			}
		}
	}
	if err := add(overridesFile); errors.Is(err, fs.ErrNotExist) {
		delete(files, overridesFile)
	} else if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", nil, err
	}
	file = filepath.Join(outDir, PackArchive)
	return file, p, writeArchive(file, files)
}

func writeArchive(file string, files map[string][]byte) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(files[n]))}); err != nil {
			return err
		}
		if _, err := tw.Write(files[n]); err != nil {
			return err
		}
	}
	return errors.Join(tw.Close(), gz.Close(), f.Sync())
}

// openArchive unpacks an approved pack and checks that its files are the ones it names.
func openArchive(archive, dir string) (*Pack, error) {
	if err := extract(archive, dir); err != nil {
		return nil, err
	}
	p, err := readPack(dir)
	if err != nil {
		return nil, err
	}
	for _, f := range p.Files {
		if !filepath.IsLocal(filepathOf(f.File)) || f.Source != "" && !filepath.IsLocal(filepathOf(f.Source)) {
			return nil, fmt.Errorf("path %q leaves the pack", f.File)
		}
		got, err := fileSHA(p.path(originalsFolder, filepathOf(f.File)))
		if err != nil {
			return nil, err
		}
		if got != f.SHA256 {
			return nil, fmt.Errorf("%s is not the file the pack names", f.File)
		}
	}
	return p, nil
}

const maxFormsBytes = 500 << 20

// CollectForms copies folders, single files and what zip files hold into dir, which is how
// forms arrive with a request.
func CollectForms(paths []string, dir string) error {
	var total int64
	save := func(name string, r io.Reader) error {
		if !filepath.IsLocal(filepathOf(name)) {
			return fmt.Errorf("refusing entry %q", name)
		}
		raw, err := io.ReadAll(io.LimitReader(r, maxFormsBytes+1))
		if err != nil {
			return err
		}
		if total += int64(len(raw)); total > maxFormsBytes {
			return errors.New("the forms are larger than 500 MiB")
		}
		return writeFile(filepath.Join(dir, filepathOf(name)), raw)
	}
	one := func(file, name string) error {
		if !hasExt(file, ".zip") {
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			return save(name, f)
		}
		z, err := zip.OpenReader(file)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		defer z.Close()
		for _, e := range z.File {
			if e.FileInfo().IsDir() || strings.HasPrefix(e.Name, "__MACOSX/") {
				continue
			}
			r, err := e.Open()
			if err != nil {
				return err
			}
			err = save(e.Name, r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range paths {
		st, err := os.Stat(root)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			if err := one(root, filepath.Base(root)); err != nil {
				return err
			}
			continue
		}
		err = filepath.WalkDir(root, func(file string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() {
				return err
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			return one(file, filepath.ToSlash(rel))
		})
		if err != nil {
			return err
		}
	}
	return nil
}
