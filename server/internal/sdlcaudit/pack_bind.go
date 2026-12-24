package sdlcaudit

import (
	"bytes"
	"cmp"
	"encoding/json"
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

// PackInput is what an agent, or a person in overrides.yaml, says about the files.
type PackInput struct {
	Files     []FileInput    `yaml:"files" json:"files,omitempty"`
	Lists     []ListInput    `yaml:"lists" json:"lists,omitempty"`
	Bindings  []SlotInput    `yaml:"bindings" json:"bindings,omitempty"`
	Questions []QuestionNote `yaml:"questions" json:"questions,omitempty"`
	Items     []AuditItem    `yaml:"items" json:"items,omitempty"`
	Documents []DocumentType `yaml:"documents" json:"documents,omitempty"`
	Criteria  []Criterion    `yaml:"criteria" json:"criteria,omitempty"`
	Rules     []Rule         `yaml:"rules" json:"rules,omitempty"`
}

// FileInput describes a file. An empty field leaves what is known.
type FileInput struct {
	File         string   `yaml:"file" json:"file"` // id or name
	Role         string   `yaml:"role" json:"role,omitempty"`
	Name         string   `yaml:"name" json:"name,omitempty"`
	Output       string   `yaml:"output" json:"output,omitempty"`
	Each         string   `yaml:"each" json:"each,omitempty"`
	Replaces     []string `yaml:"replaces" json:"replaces,omitempty"`
	Items        []string `yaml:"items" json:"items,omitempty"`
	When         []string `yaml:"when" json:"when,omitempty"`
	SupersededBy string   `yaml:"superseded_by" json:"superseded_by,omitempty"`
	Confidential *bool    `yaml:"confidential" json:"confidential,omitempty"`
}

// ListInput says which built-in checklists a list of the organisation takes the place of,
// or which audit items it belongs to.
type ListInput struct {
	List     string   `yaml:"list" json:"list"`
	Name     string   `yaml:"name" json:"name,omitempty"`
	Replaces []string `yaml:"replaces" json:"replaces,omitempty"`
	Items    []string `yaml:"items" json:"items,omitempty"`
}

type SlotInput struct {
	File   string `yaml:"file" json:"file"`
	Slot   string `yaml:"slot" json:"slot"` // id, or the label when only one slot of the file has it
	Use    string `yaml:"use" json:"use"`
	Target string `yaml:"target" json:"target,omitempty"`
}

// QuestionNote is what a question means beyond its text.
type QuestionNote struct {
	Question   string            `yaml:"question" json:"question"` // "<list>/<number>"
	Auto       string            `yaml:"auto" json:"auto,omitempty"`
	Expect     string            `yaml:"expect" json:"expect,omitempty"`
	WhenAnswer map[string]string `yaml:"when_answer" json:"when_answer,omitempty"`
	When       []string          `yaml:"when" json:"when,omitempty"`
	DocTypes   []string          `yaml:"doc_types" json:"doc_types,omitempty"`
	Inherit    bool              `yaml:"inherit" json:"inherit,omitempty"`
	PerSystem  bool              `yaml:"per_system" json:"per_system,omitempty"`
	Optional   *bool             `yaml:"optional" json:"optional,omitempty"`
}

type BindReport struct {
	Saved    int      `json:"saved"`
	Problems []string `json:"problems"`
}

const (
	changesFile   = "changes.jsonl"
	overridesFile = "overrides.yaml"
)

// packEdit is one line of changes.jsonl. Tasks that run at the same time each add lines,
// and the bundles join them.
type packEdit struct {
	Bind   *PackInput   `json:"bind,omitempty"`
	Reject *PackRejects `json:"reject,omitempty"`
}

// PackRejects is what the independent check refused. The slots stay empty and the
// questions go to an agent like any other.
type PackRejects struct {
	Slots     []SlotInput `json:"slots,omitempty"` // file and slot
	Questions []string    `json:"questions,omitempty"`
	Rules     []string    `json:"rules,omitempty"` // targets
	Reason    string      `json:"reason,omitempty"`
}

// openPack reads the pack of a run with every change made to it since.
func openPack(dir string) (*Pack, error) {
	p, err := readPack(dir)
	if err != nil {
		return nil, err
	}
	edits, err := readJSONL[packEdit](p.path(changesFile))
	if err != nil {
		return nil, err
	}
	for _, e := range edits {
		if e.Bind != nil {
			p.apply(*e.Bind, "agent")
		}
	}
	for _, e := range edits { // a refusal stands whichever line comes first
		if e.Reject != nil {
			p.refuse(*e.Reject)
		}
	}
	over, err := p.overrides()
	if err != nil {
		return nil, err
	}
	p.overrideProblems = p.apply(over, "override").Problems
	return p, nil
}

func (p *Pack) overrides() (PackInput, error) {
	var in PackInput
	raw, err := os.ReadFile(p.path(overridesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return in, nil
	}
	if err != nil {
		return in, err
	}
	if err := decodeStrict(raw, &in); err != nil {
		return in, fmt.Errorf("%s: %w", overridesFile, err)
	}
	return in, nil
}

// ParsePackInput reads the JSON an agent wrote. An unknown field is an error, or a typo
// would drop what it says.
func ParsePackInput(raw []byte) (PackInput, error) {
	var in PackInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, fmt.Errorf("bindings: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return in, errors.New("bindings: one JSON object is expected")
	}
	return in, nil
}

// Bind keeps what is valid of in and names the rest.
func (p *Pack) Bind(in PackInput) (BindReport, error) {
	rep := p.apply(in, "agent")
	if rep.Saved == 0 {
		return rep.BindReport, nil
	}
	return rep.BindReport, appendJSONL(p.path(changesFile), packEdit{Bind: &rep.kept})
}

// Reject takes back what the independent check refused.
func (p *Pack) Reject(in PackRejects) (BindReport, error) {
	rep := p.refuse(in)
	if rep.Saved == 0 {
		return rep, nil
	}
	return rep, appendJSONL(p.path(changesFile), packEdit{Reject: &in})
}

type applied struct {
	BindReport
	kept PackInput
}

func (p *Pack) findFile(name string) *PackFile {
	if f := p.file(name); f != nil {
		return f
	}
	for i := range p.Files {
		if p.Files[i].File == name {
			return &p.Files[i]
		}
	}
	for i := range p.Files {
		if path.Base(p.Files[i].File) == name {
			return &p.Files[i]
		}
	}
	return nil
}

func (f *PackFile) findSlot(name string) (Slot, error) {
	var same []Slot
	for _, s := range f.Slots {
		if s.ID == name {
			return s, nil
		}
		if normalize(s.Label) == normalize(name) && s.Kind != "table" {
			same = append(same, s)
		}
	}
	switch len(same) {
	case 0:
		return Slot{}, fmt.Errorf("file %s has no slot %q", f.ID, name)
	case 1:
		return same[0], nil
	}
	ids := []string{}
	for _, s := range same {
		ids = append(ids, s.ID)
	}
	return Slot{}, fmt.Errorf("file %s has several slots %q; use one of the ids %s", f.ID, name, strings.Join(ids, ", "))
}

func (f *PackFile) bind(b Binding) {
	if i := slices.IndexFunc(f.Bindings, func(o Binding) bool { return o.Slot == b.Slot }); i >= 0 {
		f.Bindings[i] = b
		return
	}
	f.Bindings = append(f.Bindings, b)
}

func (p *Pack) apply(in PackInput, by string) applied {
	rep := applied{BindReport: BindReport{Problems: []string{}}}
	try := func(what string, err error, keep func()) {
		if err != nil {
			rep.Problems = append(rep.Problems, what+": "+err.Error())
			return
		}
		keep()
		rep.Saved++
	}
	for _, d := range in.Documents {
		try("document type "+d.ID, p.addDocument(d), func() { rep.kept.Documents = append(rep.kept.Documents, d) })
	}
	for _, c := range in.Criteria {
		try("criterion "+c.ID, p.addCriterion(c), func() { rep.kept.Criteria = append(rep.kept.Criteria, c) })
	}
	for _, i := range in.Items {
		try("item "+i.ID, p.addItem(i), func() { rep.kept.Items = append(rep.kept.Items, i) })
	}
	for _, x := range in.Files {
		try("file "+x.File, p.setFile(x), func() { rep.kept.Files = append(rep.kept.Files, x) })
	}
	for _, x := range in.Lists {
		try("list "+x.List, p.setList(x), func() { rep.kept.Lists = append(rep.kept.Lists, x) })
	}
	// Tables first: the fields of a column depend on the list of its table.
	bindings := slices.Clone(in.Bindings)
	slices.SortStableFunc(bindings, func(a, b SlotInput) int {
		return cmp.Compare(map[bool]int{true: 0, false: 1}[a.Use == "repeat"], map[bool]int{true: 0, false: 1}[b.Use == "repeat"])
	})
	for _, x := range bindings {
		slot, err := p.setSlot(x, by)
		try(fmt.Sprintf("slot %s of %s", x.Slot, x.File), err, func() {
			x.Slot = slot
			rep.kept.Bindings = append(rep.kept.Bindings, x)
		})
	}
	for _, q := range in.Questions {
		try("question "+q.Question, p.setQuestion(q), func() { rep.kept.Questions = append(rep.kept.Questions, q) })
	}
	for _, r := range in.Rules {
		try("limit "+r.Target, p.setRule(r), func() { rep.kept.Rules = append(rep.kept.Rules, r) })
	}
	return rep
}

func (p *Pack) refuse(in PackRejects) BindReport {
	rep := BindReport{Problems: []string{}}
	for _, x := range in.Slots {
		f := p.findFile(x.File)
		if f == nil {
			rep.Problems = append(rep.Problems, fmt.Sprintf("there is no file %q", x.File))
			continue
		}
		s, err := f.findSlot(x.Slot)
		if err != nil {
			rep.Problems = append(rep.Problems, err.Error())
			continue
		}
		f.bind(Binding{Slot: s.ID, Use: "human", Target: cmp.Or(in.Reason, "Người kiểm chưa chấp nhận ý nghĩa của ô"), By: "gate", State: "rejected"})
		rep.Saved++
	}
	for _, id := range in.Questions {
		if _, ok := p.Questions[id]; !ok {
			rep.Problems = append(rep.Problems, fmt.Sprintf("nothing was said about question %q", id))
			continue
		}
		delete(p.Questions, id)
		rep.Saved++
	}
	for _, target := range in.Rules {
		if !p.forgetRule(target) {
			rep.Problems = append(rep.Problems, fmt.Sprintf("no limit was set for %q", target))
			continue
		}
		rep.Saved++
	}
	return rep
}

func (p *Pack) setFile(x FileInput) error {
	f := p.findFile(x.File)
	if f == nil {
		return errors.New("there is no such file")
	}
	if x.Role != "" {
		if err := oneOf("role", x.Role, Roles); err != nil {
			return err
		}
		if x.Role == "form" && (f.Unreadable != "" || !hasExt(f.Source, ".xlsx", ".xlsm", ".docx")) {
			return errors.New("only a readable Word or Excel file can be a form")
		}
		if x.Role == "checklist" && !slices.ContainsFunc(f.Slots, func(s Slot) bool { return s.Kind == "question" }) {
			return errors.New("the tool found no questions in it, so it cannot be a checklist; use form")
		}
	}
	if x.Output != "" && (!fs.ValidPath(x.Output) || !hasExt(x.Output, path.Ext(f.Source))) {
		return fmt.Errorf("output %q must be a path inside the report that ends in %s", x.Output, path.Ext(f.Source))
	}
	if x.Each != "" && (x.Each != "subject" || !strings.Contains(cmp.Or(x.Output, f.Output), "{subject}")) {
		return errors.New("each can only be subject, and the output then needs {subject}")
	}
	if x.SupersededBy != "" {
		newer := p.findFile(x.SupersededBy)
		if newer == nil || newer == f {
			return fmt.Errorf("there is no other file %q", x.SupersededBy)
		}
		for n := newer; n != nil; n = p.file(n.SupersededBy) {
			if n.SupersededBy == f.ID {
				return errors.New("the two files would replace each other")
			}
		}
		f.SupersededBy = newer.ID
	}
	for _, id := range x.Replaces {
		if !slices.ContainsFunc(builtinCriteria().Forms, func(o FormSpec) bool { return o.ID == id && o.Kind != "checklist" }) {
			return fmt.Errorf("there is no built-in form %q", id)
		}
	}
	for _, id := range x.Items {
		if !p.hasItem(id) {
			return fmt.Errorf("there is no audit item %q", id)
		}
	}
	f.Role, f.State = cmp.Or(x.Role, f.Role), "ok"
	f.Name, f.Output, f.Each = cmp.Or(x.Name, f.Name), cmp.Or(x.Output, f.Output), cmp.Or(x.Each, f.Each)
	if x.Replaces != nil {
		f.Replaces = x.Replaces
	}
	if x.Items != nil {
		f.Items = x.Items
	}
	if x.When != nil {
		f.When = x.When
	}
	if x.Confidential != nil {
		f.Secret = *x.Confidential
	}
	return nil
}

func (p *Pack) hasItem(id string) bool {
	return slices.ContainsFunc(append(slices.Clone(builtinCriteria().Items), p.Items...), func(i AuditItem) bool { return i.ID == id })
}

func (p *Pack) documentTypes() []DocumentType {
	return mergeByID(builtinCriteria().Documents, p.Documents, func(d DocumentType) string { return d.ID })
}

func (p *Pack) setList(x ListInput) error {
	l, ok := p.Lists[x.List]
	if !ok {
		return errors.New("there is no such list")
	}
	for _, id := range x.Replaces {
		if _, ok := builtinCriteria().Checklists[id]; !ok {
			return fmt.Errorf("there is no built-in checklist %q", id)
		}
	}
	for _, id := range x.Items {
		if !p.hasItem(id) {
			return fmt.Errorf("there is no audit item %q", id)
		}
	}
	l.Name = cmp.Or(x.Name, l.Name)
	if x.Replaces != nil {
		l.Replaces = x.Replaces
	}
	if x.Items != nil {
		l.Items = x.Items
	}
	l.State = "ok"
	p.Lists[x.List] = l
	return nil
}

// setSlot gives a slot a meaning from the vocabulary and returns the slot's id.
func (p *Pack) setSlot(x SlotInput, by string) (string, error) {
	f := p.findFile(x.File)
	if f == nil {
		return "", errors.New("there is no such file")
	}
	s, err := f.findSlot(x.Slot)
	if err != nil {
		return "", err
	}
	if err := p.checkMeaning(f, s, x.Use, x.Target); err != nil {
		return "", err
	}
	f.bind(Binding{Slot: s.ID, Use: x.Use, Target: x.Target, By: by, State: "ok"})
	return s.ID, nil
}

func (p *Pack) checkMeaning(f *PackFile, s Slot, use, target string) error {
	if s.Kind == "question" {
		return errors.New("a question is bound by the tool; describe it under questions")
	}
	asks := s.Table != "" && f.asks(s.Table) || s.Kind == "table" && f.asks(s.ID)
	switch use {
	case "field":
		if s.Kind == "table" {
			return errors.New("a table is repeat, human or keep")
		}
		if s.Kind == "column" {
			if asks {
				return errors.New("a column beside questions takes answer, human or keep")
			}
			b, _ := bindingOf(f.Bindings, s.Table)
			if b.Use != "repeat" {
				return errors.New("bind its table to a list with repeat first")
			}
			if !strings.HasPrefix(target, ".") && !strings.Contains(target, " .") {
				return fmt.Errorf("target %q must be a field of the list %s, such as .status", target, b.Target)
			}
			return checkMark(target, b.Target)
		}
		return checkMark(target, "")
	case "text":
		if !slices.Contains(vocabulary().Texts, target) || s.Kind == "table" || s.Kind == "column" {
			return fmt.Errorf("target %q is not a text; use one of: %s", target, strings.Join(vocabulary().Texts, ", "))
		}
	case "answer":
		if s.Kind != "column" || !asks {
			return errors.New("only a column beside questions takes an answer")
		}
		role, _, _ := strings.Cut(target, "@")
		return oneOf("target", role, vocabulary().ColumnRoles)
	case "repeat":
		if s.Kind != "table" || asks {
			return errors.New("only a table without questions repeats")
		}
		if _, err := formSample(builtinCriteria()).elements(target); err != nil {
			return err
		}
	case "human":
		if strings.TrimSpace(target) == "" {
			return errors.New("human needs a reason in target")
		}
	case "keep":
	default:
		return oneOf("use", use, slices.DeleteFunc(slices.Clone(Uses), func(u string) bool { return u == "question" }))
	}
	return nil
}

// checkMark tries a mark on sample data. Ids of items, documents and checklists are only
// known when the pack is compiled.
func checkMark(mark, list string) error {
	d := formSample(builtinCriteria())
	var row FormData
	if list != "" {
		elements, err := d.elements(list)
		if err != nil {
			return err
		}
		if len(elements) > 0 {
			row = numbered(elements[0], 0)
		}
	}
	if strings.ContainsAny(mark, "{}#") {
		return fmt.Errorf("target %q must be a field or a mark without braces", mark)
	}
	if verb, refs, ok := strings.Cut(mark, " "); ok && slices.Contains([]string{"result", "note", "tick"}, verb) && !strings.HasPrefix(refs, ".") {
		refs, status, _ := strings.Cut(refs, " ")
		for ref := range strings.SplitSeq(refs, ",") {
			kind, id, _ := strings.Cut(ref, ":")
			if !slices.Contains([]string{"item", "checklist", "criterion"}, kind) || id == "" {
				return fmt.Errorf("%q is not item:<id>, checklist:<id> or criterion:<id>", ref)
			}
		}
		if verb != "tick" {
			return nil
		}
		mark = "tick item:" + builtinCriteria().Items[0].ID + " " + status
	}
	if strings.HasPrefix(mark, "masked") {
		return errors.New("masked is for the tool's own forms")
	}
	_, err := d.valueOf(mark, row)
	return err
}

func (p *Pack) setQuestion(q QuestionNote) error {
	list, id, _ := strings.Cut(q.Question, "/")
	known := map[string]bool{}
	for _, f := range p.Files {
		for _, b := range f.Bindings {
			if b.Use == "question" {
				known[b.Target] = true
			}
		}
	}
	if !known[q.Question] {
		return errors.New("there is no such question")
	}
	if q.Auto != "" && !slices.Contains(vocabulary().AutoChecks, q.Auto) {
		return fmt.Errorf("auto %q is not a check of the tool; use one of: %s", q.Auto, strings.Join(vocabulary().AutoChecks, ", "))
	}
	if q.Expect != "" {
		if err := oneOf("expect", q.Expect, []string{"yes", "mentioned"}); err != nil {
			return err
		}
	}
	for other, v := range q.WhenAnswer {
		if !known[list+"/"+other] || other == id {
			return fmt.Errorf("when_answer names the unknown question %q of list %s", other, list)
		}
		if err := oneOf("when_answer", v, []string{"yes", "no"}); err != nil {
			return err
		}
	}
	types := p.documentTypes()
	for _, d := range q.DocTypes {
		if !slices.ContainsFunc(types, func(t DocumentType) bool { return t.ID == d }) {
			return fmt.Errorf("there is no document type %q", d)
		}
	}
	p.Questions[q.Question] = q
	return nil
}

func (p *Pack) addItem(i AuditItem) error {
	if i.ID == "" || strings.TrimSpace(i.Name) == "" {
		return errors.New("it needs an id and a name")
	}
	if err := oneOf("kind", i.Kind, []string{"document", "execution", "supplied"}); err != nil {
		return err
	}
	if !slices.Contains(Areas, i.Area) {
		return fmt.Errorf("unknown area %q", i.Area)
	}
	types := p.documentTypes()
	for _, d := range i.DocTypes {
		if !slices.ContainsFunc(types, func(t DocumentType) bool { return t.ID == d }) {
			return fmt.Errorf("there is no document type %q", d)
		}
	}
	for _, ref := range i.Checklists {
		id, _, _ := strings.Cut(ref, "#")
		if _, own := p.Lists[id]; !own && builtinCriteria().Checklists[id].ID == "" {
			return fmt.Errorf("there is no checklist %q", id)
		}
	}
	p.Items = mergeByID(p.Items, []AuditItem{i}, func(i AuditItem) string { return i.ID })
	return nil
}

func (p *Pack) addDocument(d DocumentType) error {
	if d.ID == "" || len(d.Match) == 0 {
		return errors.New("it needs an id and a match pattern")
	}
	if problems := (Criteria{Documents: []DocumentType{d}, Thresholds: builtinCriteria().Thresholds}).Problems(); len(problems) > 0 {
		return errors.New(problems[0])
	}
	p.Documents = mergeByID(p.Documents, []DocumentType{d}, func(d DocumentType) string { return d.ID })
	return nil
}

func (p *Pack) addCriterion(c Criterion) error {
	if problems := (Criteria{Criteria: []Criterion{c}, Documents: p.documentTypes(), Thresholds: builtinCriteria().Thresholds}).Problems(); len(problems) > 0 {
		for _, x := range problems {
			if !strings.Contains(x, "belongs to no item") { // an item of the pack may name it
				return errors.New(x)
			}
		}
	}
	p.Criteria = mergeByID(p.Criteria, []Criterion{c}, func(c Criterion) string { return c.ID })
	return nil
}

// mergeByID returns base with the entries of more replacing those of the same id.
func mergeByID[T any](base, more []T, id func(T) string) []T {
	out := slices.Clone(base)
	for _, x := range more {
		if i := slices.IndexFunc(out, func(o T) bool { return id(o) == id(x) }); i >= 0 {
			out[i] = x
		} else {
			out = append(out, x)
		}
	}
	return out
}

// OpenSlot is a slot that needs a decision, with what helps to make it.
type OpenSlot struct {
	Slot    string   `json:"slot"`
	Kind    string   `json:"kind"`
	Label   string   `json:"label"`
	Context string   `json:"context,omitempty"`
	Table   string   `json:"table,omitempty"`
	Value   string   `json:"value,omitempty"`
	Options []string `json:"options,omitempty"`
	Columns []string `json:"columns,omitempty"` // of a table
	Guess   *Binding `json:"guess,omitempty"`   // used unless it is changed
	Was     string   `json:"was,omitempty"`     // the meaning it had before its text changed
}

// OpenFile is the work on one file.
type OpenFile struct {
	File         string         `json:"file"`
	Name         string         `json:"name"`
	Read         string         `json:"read"` // the original, to open and look at
	Role         string         `json:"role,omitempty"`
	RoleState    string         `json:"role_state,omitempty"` // "guess" needs a look
	Replaces     []string       `json:"replaces,omitempty"`
	Items        []string       `json:"items,omitempty"`
	Output       string         `json:"output,omitempty"`
	SupersededBy string         `json:"superseded_by,omitempty"`
	Similar      []string       `json:"similar,omitempty"` // files that may be another version of it
	Lists        []OpenList     `json:"lists,omitempty"`
	Slots        []OpenSlot     `json:"slots"`
	Questions    []OpenQuestion `json:"questions"`       // new and reworded ones
	Rules        []Rule         `json:"rules,omitempty"` // limits already taken from it
}

type OpenList struct {
	List     string   `json:"list"`
	Name     string   `json:"name"`
	Replaces []string `json:"replaces,omitempty"`
	Items    []string `json:"items,omitempty"`
}

type OpenQuestion struct {
	Question string        `json:"question"`
	Section  string        `json:"section,omitempty"`
	Text     string        `json:"text"`
	Note     *QuestionNote `json:"note,omitempty"` // what is known or guessed
}

// WriteText saves the readable text of the files of a draft in dir and points to it.
func (p *Pack) WriteText(draft []OpenFile, dir string) error {
	for i := range draft {
		d, err := ReadDocument(draft[i].Read)
		if err != nil || d.Unreadable != "" {
			continue // status names it
		}
		var b strings.Builder
		for _, s := range d.Sections {
			if s.Heading != "" {
				fmt.Fprintf(&b, "\n# %s\n", s.Heading)
			}
			b.WriteString(s.Text + "\n")
		}
		file := filepath.Join(dir, draft[i].File+".txt")
		if err := writeFile(file, []byte(b.String())); err != nil {
			return err
		}
		draft[i].Read = file
	}
	return nil
}

// PackStatus is what is known about a pack and what is left to decide.
type PackStatus struct {
	ID        string       `json:"id"`
	OpenSlots int          `json:"open_slots"`
	Open      int          `json:"open"` // slots, roles and questions together
	Parts     int          `json:"parts"`
	Files     []FileStatus `json:"files"`
	Rules     []Rule       `json:"rules"`
	NoLimit   []string     `json:"no_limit"` // limits that were dropped; look for new ones in the regulations
	Changes   []PackChange `json:"changes"`  // since the approved pack
	Problems  []string     `json:"problems"` // of overrides.yaml
}

type FileStatus struct {
	File         string   `json:"file"`
	Name         string   `json:"name"`
	Role         string   `json:"role"`
	RoleState    string   `json:"role_state"`
	Replaces     []string `json:"replaces,omitempty"`
	SupersededBy string   `json:"superseded_by,omitempty"`
	Open         int      `json:"open"`
	Unreadable   string   `json:"unreadable,omitempty"`
}

func (p *Pack) Status() PackStatus {
	out := PackStatus{ID: p.ID, Parts: p.Parts(), Files: []FileStatus{}, Rules: append([]Rule{}, p.Rules...), NoLimit: append([]string{}, p.NoLimit...), Changes: []PackChange{}, Problems: append([]string{}, p.overrideProblems...)}
	for i := range p.Files {
		f := &p.Files[i]
		n := p.work(f)
		out.Open += n
		out.OpenSlots += f.openSlots()
		out.Files = append(out.Files, FileStatus{File: f.ID, Name: f.File, Role: f.Role, RoleState: f.State, Replaces: f.Replaces, SupersededBy: f.SupersededBy, Open: n, Unreadable: f.Unreadable})
	}
	if prev, err := p.before(); err == nil {
		out.Changes = PackChanges(prev, p)
	}
	return out
}

// open reports whether a slot still needs a decision.
func (f *PackFile) open(s Slot, vocabulary string) bool {
	if s.Kind == "question" || s.Kind == "formula" || f.SupersededBy != "" || f.Role != "form" && f.Role != "checklist" {
		return false
	}
	if b, ok := bindingOf(f.Bindings, s.ID); ok {
		return b.State == "guess" || b.State == "reworded"
	}
	if s.Table != "" {
		b, ok := bindingOf(f.Bindings, s.Table)
		switch {
		case ok && (b.Use == "keep" || b.Use == "human"):
			return false
		case ok && b.Use == "repeat" && s.Kind == "cell":
			return false
		case !ok && s.Kind == "column" && !f.asks(s.Table): // decide about the table first
			return false
		}
	}
	if s.Kind == "table" && (f.asks(s.ID) || f.fixedRows(s.ID)) {
		return false
	}
	return !slices.Contains(f.Left, s.ID+"@"+vocabulary)
}

func (f *PackFile) asks(table string) bool {
	return f.Role != "form" && slices.ContainsFunc(f.Slots, func(s Slot) bool { return s.Kind == "question" && s.Table == table })
}

// fixedRows reports whether the rows of a table have meanings of their own.
func (f *PackFile) fixedRows(table string) bool {
	return slices.ContainsFunc(f.Slots, func(s Slot) bool { return s.Kind == "cell" && s.Table == table })
}

func (f *PackFile) openSlots() int {
	n := 0
	for _, s := range f.Slots {
		if f.open(s, vocabulary().Version) {
			n++
		}
	}
	return n
}

// work reports whether an agent has to look at a file, and how much there is.
func (p *Pack) work(f *PackFile) int {
	n := f.openSlots()
	if f.SupersededBy == "" && f.State != "ok" {
		n++
	}
	return n + len(p.openQuestions(f))
}

func (p *Pack) openQuestions(f *PackFile) []OpenQuestion {
	out := []OpenQuestion{}
	if f.SupersededBy != "" || f.Role != "checklist" {
		return out
	}
	for _, s := range f.Slots {
		b, ok := bindingOf(f.Bindings, s.ID)
		if s.Kind != "question" || !ok || !slices.Contains(f.New, b.Target) && b.State != "reworded" {
			continue
		}
		q := OpenQuestion{Question: b.Target, Section: s.Context, Text: s.Label}
		if note, ok := p.Questions[b.Target]; ok {
			q.Note = &note
		}
		out = append(out, q)
	}
	return out
}

// Parts is into how many tasks the open work is worth splitting.
func (p *Pack) Parts() int {
	n := 0
	for i := range p.Files {
		n += p.work(&p.Files[i])
	}
	return min(1+n/slotsPerPart, maxPackParts)
}

const (
	slotsPerPart = 150
	maxPackParts = 4
)

// Draft lists the open work of one part. A file is never split over two parts.
func (p *Pack) Draft(part, parts int) []OpenFile {
	out := []OpenFile{}
	load := make([]int, max(parts, 1))
	order := []int{}
	for i := range p.Files {
		if p.work(&p.Files[i]) > 0 {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(p.work(&p.Files[b]), p.work(&p.Files[a])) })
	for _, i := range order {
		at := slices.Index(load, slices.Min(load))
		load[at] += p.work(&p.Files[i])
		if at == max(part, 1)-1 {
			out = append(out, p.openFile(&p.Files[i]))
		}
	}
	slices.SortFunc(out, func(a, b OpenFile) int { return strings.Compare(a.File, b.File) })
	return out
}

func (p *Pack) openFile(f *PackFile) OpenFile {
	o := OpenFile{File: f.ID, Name: f.File, Read: p.path(filepath.FromSlash(f.Source)), Role: f.Role, RoleState: f.State, Replaces: f.Replaces, Items: f.Items, Output: f.Output, SupersededBy: f.SupersededBy, Slots: []OpenSlot{}, Questions: p.openQuestions(f)}
	for i := range p.Files {
		if g := &p.Files[i]; g.ID != f.ID && g.SupersededBy == "" && (sharedSlots(f.Slots, g.Slots) >= sameFileSlots || slices.ContainsFunc(f.Replaces, func(id string) bool { return slices.Contains(g.Replaces, id) })) {
			o.Similar = append(o.Similar, g.ID)
		}
	}
	for _, r := range p.Rules {
		if r.File == f.ID {
			o.Rules = append(o.Rules, r)
		}
	}
	for _, id := range p.listsOf(f) {
		l := p.Lists[id]
		o.Lists = append(o.Lists, OpenList{List: id, Name: l.Name, Replaces: l.Replaces, Items: l.Items})
	}
	for _, s := range f.Slots {
		if !f.open(s, vocabulary().Version) {
			continue
		}
		x := OpenSlot{Slot: s.ID, Kind: s.Kind, Label: s.Label, Context: s.Context, Table: s.Table, Value: s.Value, Options: s.Options}
		if s.Kind == "table" {
			for _, c := range f.Slots {
				if c.Kind == "column" && c.Table == s.ID {
					x.Columns = append(x.Columns, c.Label)
				}
			}
		}
		if b, ok := bindingOf(f.Bindings, s.ID); ok {
			x.Guess = &b
			if b.State == "reworded" {
				x.Was = strings.TrimSpace(b.Use + " " + b.Target)
			}
		}
		o.Slots = append(o.Slots, x)
	}
	return o
}

// listsOf returns the checklists of a file in the order they appear.
func (p *Pack) listsOf(f *PackFile) []string {
	var out []string
	for _, s := range f.Slots {
		if b, ok := bindingOf(f.Bindings, s.ID); ok && s.Kind == "question" {
			if id, _, _ := strings.Cut(b.Target, "/"); !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}
