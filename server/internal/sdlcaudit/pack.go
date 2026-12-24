package sdlcaudit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// A form pack is what the tool knows about an organisation's own files: which places of
// each file are filled, and with what. The files change often and the meanings seldom do,
// so meanings are carried from one version of a file to the next by the text around them.

// Original is one file of the organisation, kept as it was received.
type Original struct {
	ID           string `json:"id"`   // stays the same across versions of a file
	File         string `json:"file"` // path inside originals/
	SHA256       string `json:"sha256"`
	Role         string `json:"role,omitempty"` // see Roles; "" is not decided
	SupersededBy string `json:"superseded_by,omitempty"`
	Unreadable   string `json:"unreadable,omitempty"`
}

// Roles of an original. Only a form and a checklist are filled.
var Roles = []string{"form", "checklist", "document_template", "rules", "other"}

// Slot is a place of a file that may be filled. ID comes from Kind, Label and Context
// alone, so it does not change when rows, columns or sheets move.
type Slot struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"` // "question", "column", "table", "cell", "label", "placeholder", "formula" or "signature"
	Label     string         `json:"label"`
	Context   string         `json:"context,omitempty"`
	Table     string         `json:"table,omitempty"` // the table slot this one belongs to
	Place     string         `json:"place"`           // in exactly this version of the file
	Value     string         `json:"value,omitempty"` // what the place holds now
	Prefilled bool           `json:"prefilled,omitempty"`
	Options   []string       `json:"options,omitempty"`
	Ask       *ChecklistItem `json:"ask,omitempty"` // how the tool reads a question
}

// PackFile is an original with what is known about it.
type PackFile struct {
	Original
	Source   string    `json:"source"`          // the readable file, inside the pack
	Title    string    `json:"title,omitempty"` // the first words in it
	Since    string    `json:"since,omitempty"` // the day this version was first used
	State    string    `json:"state"`           // of Role: "" until decided, then "guess" or "ok"
	Name     string    `json:"name,omitempty"`
	Output   string    `json:"output,omitempty"`   // path in the report set
	Each     string    `json:"each,omitempty"`     // see FormSpec
	Replaces []string  `json:"replaces,omitempty"` // built-in forms it takes the place of
	Items    []string  `json:"items,omitempty"`    // audit items a form reports
	When     []string  `json:"when,omitempty"`
	Secret   bool      `json:"confidential,omitempty"`
	Slots    []Slot    `json:"slots"`
	Bindings []Binding `json:"bindings"`
	New      []string  `json:"new,omitempty"`  // questions that were not in the version before
	Left     []string  `json:"left,omitempty"` // "<slot>@<vocabulary>": judged with that vocabulary and left empty

	unknown map[string]bool // slots whose mark names something this pack does not have
}

// PackList is a checklist of a pack. Next only grows, so the number of a question that is
// gone is never given to another one.
type PackList struct {
	Name     string   `json:"name"`
	Next     int      `json:"next"`
	Replaces []string `json:"replaces,omitempty"` // built-in checklists it takes the place of
	Items    []string `json:"items,omitempty"`    // audit items it belongs to
	State    string   `json:"state,omitempty"`    // as in PackFile
}

// Pack is everything known about the organisation's files. It lives in the folder "forms"
// of a run and the folder "pack" is made from it.
type Pack struct {
	Version   int                     `json:"version"`
	ID        string                  `json:"id"`
	Name      string                  `json:"name,omitempty"`
	Previous  string                  `json:"previous,omitempty"` // id of the pack this one follows
	Date      string                  `json:"date"`
	Files     []PackFile              `json:"files"`
	Lists     map[string]PackList     `json:"lists"`
	Questions map[string]QuestionNote `json:"questions"`       // by "list/question"
	Items     []AuditItem             `json:"items,omitempty"` // added to the built-in ones, or in their place
	Documents []DocumentType          `json:"documents,omitempty"`
	Criteria  []Criterion             `json:"criteria,omitempty"`

	Rules   []Rule   `json:"rules,omitempty"`
	NoLimit []string `json:"no_limit,omitempty"` // limits the organisation used to set and does not any more

	Dir              string            `json:"-"`
	texts            map[string]string // by the hash of a file
	overrideProblems []string
}

const (
	packFile        = "pack.json"
	originalsFolder = "originals"
	convertedFolder = "converted"
)

// Binding is the meaning of a slot, chosen from a closed list.
type Binding struct {
	Slot   string `json:"slot"`
	Use    string `json:"use"`              // see Uses
	Target string `json:"target,omitempty"` // by Use: a mark, a column role, a list, a text key, a reason or a question id
	By     string `json:"by,omitempty"`     // "tool", "agent", "moved" or "override"
	State  string `json:"state,omitempty"`  // "ok", "guess", "reworded" or "rejected"
}

// Uses of a slot. "question" is given by the tool only.
var Uses = []string{"field", "answer", "repeat", "text", "human", "keep", "question"}

const signatureKinds = 12 // hex digits of a slot id

func (s Slot) signature() string {
	return s.Kind + "\x00" + normalize(s.Label) + "\x00" + normalize(s.Context)
}

// identify gives every slot its id. Slots that read the same are told apart by order.
func identify(slots []Slot) {
	seen := map[string]int{}
	ids := map[string]string{} // the provisional table names of the scan -> final ids
	for i := range slots {
		s := &slots[i]
		sum := sha256.Sum256([]byte(s.signature()))
		id := hex.EncodeToString(sum[:])[:signatureKinds]
		if seen[id]++; seen[id] > 1 {
			id = fmt.Sprintf("%s#%d", id, seen[id])
		}
		if s.Kind == "table" {
			ids[s.ID] = id
		}
		s.ID = id
	}
	for i := range slots {
		slots[i].Table = ids[slots[i].Table]
	}
}

// originalFormats are the files that can be a form, a checklist or a regulation.
var originalFormats = []string{".docx", ".xlsx", ".xlsm", ".pdf", ".md", ".txt", ".doc", ".xls", ".xlsb"}

// ScanOriginals lists the files of a folder. A file that is there twice counts once.
func ScanOriginals(dir string) ([]Original, error) {
	out := []Original{}
	seen := map[string]bool{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(e.Name(), ".") && p != dir {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), "~$") || !hasExt(p, originalFormats...) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sum, err := fileSHA(p)
		if err != nil || seen[sum] {
			return err
		}
		seen[sum] = true
		out = append(out, Original{File: filepath.ToSlash(rel), SHA256: sum})
		return nil
	})
	return out, err
}

// ScanSlots finds the places of a file that may be filled. A regulation has none.
func ScanSlots(file string) ([]Slot, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var slots []Slot
	switch {
	case hasExt(file, ".xlsx", ".xlsm"):
		slots, err = scanXLSX(raw)
	case hasExt(file, ".docx"):
		slots, err = scanDOCX(raw)
	}
	identify(slots)
	return slots, err
}

// fileID makes a short id from a file name, for a file seen for the first time.
func fileID(file string, taken map[string]bool) string {
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	id := strings.Trim(strings.ToLower(slug(name)), "-")
	if r := []rune(id); len(r) > 32 {
		id = strings.Trim(string(r[:32]), "-")
	}
	if id == "" {
		id = "form"
	}
	base := id
	for n := 2; taken[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	taken[id] = true
	return id
}

func indexSlots(slots []Slot) map[string]Slot {
	out := make(map[string]Slot, len(slots))
	for _, s := range slots {
		out[s.ID] = s
	}
	return out
}

func bindingOf(list []Binding, slot string) (Binding, bool) {
	i := slices.IndexFunc(list, func(b Binding) bool { return b.Slot == slot })
	if i < 0 {
		return Binding{}, false
	}
	return list[i], true
}

func (p *Pack) path(parts ...string) string {
	return filepath.Join(append([]string{p.Dir}, parts...)...)
}

func (p *Pack) file(id string) *PackFile {
	i := slices.IndexFunc(p.Files, func(f PackFile) bool { return f.ID == id })
	if i < 0 {
		return nil
	}
	return &p.Files[i]
}

func (p *Pack) save() error { return writeJSON(p.path(packFile), p) }

func readPack(dir string) (*Pack, error) {
	p := &Pack{}
	if err := readJSON(filepath.Join(dir, packFile), p); err != nil {
		return nil, err
	}
	p.Dir = dir
	if p.Lists == nil {
		p.Lists = map[string]PackList{}
	}
	if p.Questions == nil {
		p.Questions = map[string]QuestionNote{}
	}
	return p, nil
}

// buildPack reads the files in from and carries over what prev knew about them. With whole
// set, from is the complete set and files that are not in it are gone; otherwise they stay.
func buildPack(prev *Pack, from string, whole bool, dir string) (*Pack, error) {
	p := &Pack{Version: 1, Dir: dir, Lists: map[string]PackList{}, Questions: map[string]QuestionNote{}}
	if prev == nil {
		prev = &Pack{}
	}
	p.Name, p.Previous = prev.Name, prev.ID
	p.Items, p.Documents, p.Criteria = slices.Clone(prev.Items), slices.Clone(prev.Documents), slices.Clone(prev.Criteria)
	maps.Copy(p.Lists, prev.Lists)
	maps.Copy(p.Questions, prev.Questions)
	list, err := ScanOriginals(from)
	if err != nil {
		return nil, err
	}
	now := make([]PackFile, len(list))
	for i, o := range list {
		now[i] = PackFile{Original: o}
		if known := slices.IndexFunc(prev.Files, func(f PackFile) bool { return f.SHA256 == o.SHA256 && f.Unreadable == "" }); known >= 0 {
			now[i].Slots, now[i].Title, now[i].Since = prev.Files[known].Slots, prev.Files[known].Title, prev.Files[known].Since
			continue
		}
		now[i].Source, now[i].Title, now[i].Slots, err = p.read(filepath.Join(from, filepath.FromSlash(o.File)), o)
		if err != nil {
			now[i].Unreadable, now[i].Slots = err.Error(), nil
		}
	}
	match := matchFiles(prev.Files, now)
	taken := map[string]bool{}
	for _, f := range prev.Files {
		taken[f.ID] = true
	}
	kept := map[int]bool{}
	for i := range now {
		f := &now[i]
		if f.Source == "" {
			f.Source = path.Join(originalsFolder, f.File)
		}
		before, known := match[i]
		if !known {
			f.ID = fileID(f.File, taken)
			p.numberQuestions(f, nil)
			p.guess(f)
		} else {
			kept[before] = true
			old := prev.Files[before]
			f.ID = old.ID
			same := f.SHA256 == old.SHA256 && old.Unreadable == ""
			if same {
				name, source := f.File, f.Source
				*f = old
				f.File = name
				if !strings.HasPrefix(old.Source, convertedFolder+"/") {
					f.Source = source
				}
			} else {
				f.Role, f.State, f.SupersededBy = old.Role, old.State, old.SupersededBy
				f.Name, f.Output, f.Each, f.Replaces, f.Items, f.When, f.Secret = old.Name, old.Output, old.Each, old.Replaces, old.Items, old.When, old.Secret
				if f.Role == "rules" { // its limits have to be read again
					f.State = "guess"
				}
				if f.Unreadable == "" {
					moved := MoveBindings(old.Bindings, old.Slots, f.Slots)
					f.Bindings = moved.Kept
					f.Left = carryLeft(old, moved)
					p.numberQuestions(f, moved.Kept)
					p.guess(f)
				}
			}
			if strings.HasPrefix(f.Source, convertedFolder+"/") && same {
				if _, err := copyFile(prev.path(filepath.FromSlash(f.Source)), p.path(filepath.FromSlash(f.Source))); err != nil {
					return nil, err
				}
			}
		}
		if _, err := copyFile(filepath.Join(from, filepath.FromSlash(f.File)), p.path(originalsFolder, filepath.FromSlash(f.File))); err != nil {
			return nil, err
		}
		p.Files = append(p.Files, *f)
	}
	if !whole {
		for i, f := range prev.Files {
			if kept[i] {
				continue
			}
			for slices.ContainsFunc(p.Files, func(o PackFile) bool { return o.File == f.File }) { // another file took its name
				f.File = path.Join("earlier", f.File)
			}
			if _, err := copyFile(prev.path(originalsFolder, filepath.FromSlash(prev.Files[i].File)), p.path(originalsFolder, filepath.FromSlash(f.File))); err != nil {
				return nil, err
			}
			if strings.HasPrefix(f.Source, convertedFolder+"/") {
				if _, err := copyFile(prev.path(filepath.FromSlash(f.Source)), p.path(filepath.FromSlash(f.Source))); err != nil {
					return nil, err
				}
			} else {
				f.Source = path.Join(originalsFolder, f.File)
			}
			p.Files = append(p.Files, f)
		}
	}
	for i := range p.Files {
		if p.file(p.Files[i].SupersededBy) == nil {
			p.Files[i].SupersededBy = ""
		}
	}
	slices.SortFunc(p.Files, func(a, b PackFile) int { return strings.Compare(a.ID, b.ID) })
	p.carryRules(prev)
	return p, nil
}

// carryLeft keeps the decision to leave a slot empty when its text did not change.
func carryLeft(old PackFile, moved MoveReport) []string {
	var out []string
	for _, pair := range moved.Pairs {
		for _, l := range old.Left {
			if id, version, _ := strings.Cut(l, "@"); pair.Similarity == 1 && id == pair.Before.ID {
				out = append(out, pair.After.ID+"@"+version)
			}
		}
	}
	return out
}

// read finds the slots of a file. An old format is converted first; source is then the
// converted copy.
func (p *Pack) read(file string, o Original) (source, title string, slots []Slot, err error) {
	if hasExt(file, ".xls", ".doc", ".xlsb") {
		out := path.Join(convertedFolder, o.SHA256[:signatureKinds])
		if err := os.MkdirAll(p.path(filepath.FromSlash(out)), 0o755); err != nil {
			return "", "", nil, err
		}
		if file, err = convertOld(file, p.path(filepath.FromSlash(out))); err != nil {
			return "", "", nil, err
		}
		source = path.Join(out, filepath.Base(file))
	}
	slots, err = ScanSlots(file)
	return source, firstWords(file), slots, err
}

// firstWords returns what a file says it is.
func firstWords(file string) string {
	d, err := ReadDocument(file)
	if err != nil {
		return ""
	}
	var out []string
	for _, s := range d.Sections {
		for line := range strings.Lines(s.Heading + "\n" + s.Text) {
			if line = label(line); len([]rune(line)) > 3 {
				out = append(out, line)
			}
			if len(out) == 6 {
				return clip(strings.Join(out, " / "), maxLabel)
			}
		}
	}
	return clip(strings.Join(out, " / "), maxLabel)
}

const (
	sameFileSlots = 0.5
	sameFileName  = 0.7
)

// matchFiles finds the earlier version of each file: the same bytes, then the same name,
// then the most slots in common, then a name that is nearly the same.
func matchFiles(before, now []PackFile) map[int]int {
	out, used := map[int]int{}, map[int]bool{}
	pass := func(score func(a, b PackFile) float64, least float64) {
		type pair struct {
			i, j int
			s    float64
		}
		var list []pair
		for i, a := range now {
			if _, done := out[i]; done {
				continue
			}
			for j, b := range before {
				if s := score(a, b); !used[j] && s >= least {
					list = append(list, pair{i, j, s})
				}
			}
		}
		slices.SortStableFunc(list, func(a, b pair) int { return cmp.Compare(b.s, a.s) })
		for _, x := range list {
			if _, done := out[x.i]; !done && !used[x.j] {
				out[x.i], used[x.j] = x.j, true
			}
		}
	}
	same := func(ok bool) float64 {
		if ok {
			return 1
		}
		return 0
	}
	name := func(f PackFile) string { return normalize(strings.TrimSuffix(path.Base(f.File), path.Ext(f.File))) }
	pass(func(a, b PackFile) float64 { return same(a.SHA256 == b.SHA256) }, 1)
	pass(func(a, b PackFile) float64 { return same(name(a) == name(b)) }, 1)
	pass(func(a, b PackFile) float64 { return sharedSlots(a.Slots, b.Slots) }, sameFileSlots)
	pass(func(a, b PackFile) float64 {
		if !strings.EqualFold(path.Ext(a.File), path.Ext(b.File)) {
			return 0
		}
		return similarity(name(a), name(b))
	}, sameFileName)
	return out
}

func sharedSlots(a, b []Slot) float64 {
	if len(a) < 5 || len(b) < 5 {
		return 0
	}
	have := map[string]bool{}
	for _, s := range a {
		have[s.ID] = true
	}
	n := 0
	for _, s := range b {
		if have[s.ID] {
			n++
		}
	}
	return float64(n) / float64(min(len(a), len(b)))
}

// numberQuestions gives every question of a file its list and number. Questions carried
// over keep theirs; a table keeps the list most of its questions came from.
func (p *Pack) numberQuestions(f *PackFile, kept []Binding) {
	var tables []string
	questions := map[string][]Slot{}
	titles := map[string]string{}
	for _, s := range f.Slots {
		switch s.Kind {
		case "table":
			titles[s.ID] = s.Context
		case "question":
			if questions[s.Table] == nil {
				tables = append(tables, s.Table)
			}
			questions[s.Table] = append(questions[s.Table], s)
		}
	}
	lists := map[string]string{} // table -> list
	votes := map[string]map[string]int{}
	for t, list := range questions {
		votes[t] = map[string]int{}
		for _, q := range list {
			if b, ok := bindingOf(kept, q.ID); ok {
				id, _, _ := strings.Cut(b.Target, "/")
				votes[t][id]++
			}
		}
	}
	used := map[string]bool{}
	for {
		table, best := "", ""
		for _, t := range tables {
			for _, id := range slices.Sorted(maps.Keys(votes[t])) {
				if lists[t] == "" && !used[id] && (table == "" || votes[t][id] > votes[table][best]) {
					table, best = t, id
				}
			}
		}
		if table == "" {
			break
		}
		lists[table], used[best] = best, true
	}
	taken := map[string]bool{}
	for id := range p.Lists {
		taken[id] = true
	}
	for _, t := range tables {
		id := lists[t]
		if id == "" {
			id = fileID(f.ID, taken)
			p.Lists[id] = PackList{Next: 1}
		}
		l := p.Lists[id]
		l.Name = cmp.Or(titles[t], strings.TrimSuffix(path.Base(f.File), path.Ext(f.File)))
		for _, q := range questions[t] {
			if i := slices.IndexFunc(f.Bindings, func(b Binding) bool { return b.Slot == q.ID }); i >= 0 {
				if from, _, _ := strings.Cut(f.Bindings[i].Target, "/"); from == id {
					continue
				}
				f.Bindings = slices.Delete(f.Bindings, i, i+1)
			}
			f.Bindings = append(f.Bindings, Binding{Slot: q.ID, Use: "question", Target: fmt.Sprintf("%s/q%d", id, l.Next), By: "tool", State: "ok"})
			f.New = append(f.New, fmt.Sprintf("%s/q%d", id, l.Next))
			l.Next++
		}
		p.Lists[id] = l
	}
}

// FileChange is a file that is not what the previous pack had.
type FileChange struct {
	ID     string `json:"id"`
	File   string `json:"file"`
	Change string `json:"change"` // "added", "changed" or "removed"
}

// changedFiles compares two packs by the bytes of their files. A new name is no change.
func changedFiles(prev, now *Pack) []FileChange {
	out := []FileChange{}
	if prev == nil {
		prev = &Pack{}
	}
	for _, f := range now.Files {
		switch old := prev.file(f.ID); {
		case old == nil:
			out = append(out, FileChange{f.ID, f.File, "added"})
		case old.SHA256 != f.SHA256:
			out = append(out, FileChange{f.ID, f.File, "changed"})
		}
	}
	for _, f := range prev.Files {
		if now.file(f.ID) == nil {
			out = append(out, FileChange{f.ID, f.File, "removed"})
		}
	}
	return out
}
