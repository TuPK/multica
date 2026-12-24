package sdlcaudit

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/xuri/excelize/v2"
)

const (
	compiledFile    = "compiled.json"
	templatesFolder = "templates"
	blankFolder     = "bieu-mau-chua-dien"
	blankSpace      = "…………"
	maxBlanks       = 15 // named for one form in the list of places left for a person
)

// CompileReport says how much of the pack is the organisation's own.
type CompileReport struct {
	PackID   string         `json:"pack_id"`
	Defaults []string       `json:"defaults"` // parts that are the built-in ones, which makes a verdict provisional
	Problems []ProbeProblem `json:"problems"`
}

// ProbeProblem is what the trial fill of a form showed.
type ProbeProblem struct {
	File    string `json:"file"`
	Slot    string `json:"slot,omitempty"`
	Rule    string `json:"rule"` // "misplaced", "stale", "touched", "unreadable"; "formula" and "unbound" do not stop the form
	Detail  string `json:"detail"`
	Warning bool   `json:"warning,omitempty"`
}

// formTemplate is a form of the organisation with marks in its slots.
type formTemplate struct {
	raw    []byte
	lists  []Checklist
	blanks []string
}

// Compile writes the folder the rest of the package reads. A form that fails its trial
// fill is left out: its built-in form is used and the original goes out unfilled.
func (p *Pack) Compile(out string) (CompileReport, error) {
	rep := CompileReport{PackID: p.ID, Defaults: []string{}, Problems: []ProbeProblem{}}
	if err := os.RemoveAll(out); err != nil {
		return rep, err
	}
	broken := map[string]bool{}
	c, templates := p.criteria(broken)
	if bad := p.unknownMarks(c); len(bad) > 0 {
		rep.Problems = append(rep.Problems, bad...)
		c, templates = p.criteria(broken)
	}
	results := make([][]ProbeProblem, len(p.Files))
	p.eachFile(func(i int, f *PackFile) {
		if t, ok := templates[f.ID]; ok {
			results[i] = p.probe(f, t, c)
		} else {
			results[i] = []ProbeProblem{{File: f.ID, Rule: "unreadable", Detail: cmp.Or(f.Unreadable, "the form could not be prepared")}}
		}
	})
	for i, found := range results {
		f := &p.Files[i]
		rep.Problems = append(rep.Problems, found...)
		if slices.ContainsFunc(found, func(x ProbeProblem) bool { return !x.Warning }) {
			broken[f.ID] = true
		}
	}
	if len(broken) > 0 {
		c, templates = p.criteria(broken)
	}
	for id, list := range c.Checklists {
		if _, own := p.Lists[id]; !own {
			rep.Defaults = append(rep.Defaults, "checklist "+list.ID)
		}
	}
	slices.Sort(rep.Defaults)
	for _, f := range c.Forms {
		file, ok := strings.CutPrefix(f.File, templatesFolder+"/")
		if !ok {
			continue
		}
		id := strings.TrimSuffix(file, path.Ext(file))
		raw := templates[id].raw
		if f.Kind == "blank" {
			var err error
			if raw, err = os.ReadFile(p.path(originalsFolder, filepath.FromSlash(p.file(id).File))); err != nil {
				return rep, err
			}
		}
		if err := writeFile(filepath.Join(out, filepath.FromSlash(f.File)), raw); err != nil {
			return rep, err
		}
	}
	for _, f := range p.Files {
		if f.Role == "document_template" && f.SupersededBy == "" && f.Unreadable == "" {
			if _, err := copyFile(p.path(filepath.FromSlash(f.Source)), filepath.Join(out, originalsFolder, f.ID+path.Ext(f.Source))); err != nil {
				return rep, err
			}
		}
	}
	return rep, p.write(out, c, rep)
}

func (p *Pack) write(out string, c Criteria, rep CompileReport) error {
	for file, v := range map[string]any{
		"items.yaml": map[string]any{"version": 1, "items": c.Items}, "forms.yaml": map[string]any{"version": 1, "forms": c.Forms},
		"documents.yaml": map[string]any{"version": 1, "documents": c.Documents}, "criteria.yaml": map[string]any{"version": 1, "criteria": c.Criteria},
	} {
		if err := os.MkdirAll(filepath.Join(out, "checklists"), 0o755); err != nil {
			return err
		}
		if err := writeYAML(filepath.Join(out, file), v); err != nil {
			return err
		}
	}
	if len(p.Rules)+len(p.NoLimit) > 0 {
		t := p.thresholds()
		t.Version = 1
		if err := writeYAML(filepath.Join(out, "thresholds.yaml"), t); err != nil {
			return err
		}
	}
	for id, list := range c.Checklists {
		if err := writeYAML(filepath.Join(out, "checklists", id+".yaml"), list); err != nil {
			return err
		}
	}
	return writeJSON(filepath.Join(out, compiledFile), rep)
}

// active reports whether a file takes part in the report set.
func (f *PackFile) active() bool {
	return f.SupersededBy == "" && (f.Role == "form" || f.Role == "checklist")
}

// eachFile works on the files of the report set at the same time.
func (p *Pack) eachFile(do func(i int, f *PackFile)) {
	var wg sync.WaitGroup
	slot := make(chan struct{}, max(1, min(runtime.NumCPU()/2, 8)))
	for i := range p.Files {
		if f := &p.Files[i]; f.active() {
			wg.Go(func() {
				slot <- struct{}{}
				defer func() { <-slot }()
				do(i, f)
			})
		}
	}
	wg.Wait()
}

// criteria puts the organisation's lists, items and forms in the place of the built-in ones.
func (p *Pack) criteria(broken map[string]bool) (Criteria, map[string]formTemplate) {
	base := builtinCriteria()
	c := Criteria{Criteria: mergeByID(base.Criteria, p.Criteria, func(k Criterion) string { return k.ID }), Documents: p.documentTypes(), Thresholds: base.Thresholds, Checklists: map[string]Checklist{}}
	templates := map[string]formTemplate{}
	order := []string{}
	made := make([]*formTemplate, len(p.Files))
	p.eachFile(func(i int, f *PackFile) {
		if f.Unreadable == "" {
			if t, err := p.template(f); err == nil { // else Compile reports it and the built-in form is used
				made[i] = &t
			}
		}
	})
	for i, t := range made {
		if t == nil {
			continue
		}
		templates[p.Files[i].ID] = *t
		for _, l := range t.lists {
			c.Checklists[l.ID] = l
			order = append(order, l.ID)
		}
	}
	p.items(&c, order)
	for _, i := range c.Items {
		for _, ref := range i.Checklists {
			id, _, _ := strings.Cut(ref, "#")
			if _, ok := c.Checklists[id]; !ok {
				c.Checklists[id] = base.Checklists[id]
			}
		}
	}
	p.forms(&c, templates, broken)
	return c, templates
}

func (p *Pack) items(c *Criteria, lists []string) {
	stand := map[string][]string{} // built-in list -> the lists in its place
	for _, id := range lists {
		for _, old := range p.Lists[id].Replaces {
			stand[old] = append(stand[old], id)
		}
	}
	add := func(i *AuditItem, ref string) {
		if !slices.Contains(i.Checklists, ref) {
			i.Checklists = append(i.Checklists, ref)
		}
	}
	for _, i := range builtinCriteria().Items {
		refs := i.Checklists
		i.Checklists = nil
		for _, ref := range refs {
			old, section, partial := strings.Cut(ref, "#")
			own, replaced := stand[old]
			if !replaced {
				add(&i, ref)
			}
			for _, id := range own {
				if !partial {
					add(&i, id)
				} else if _, q, ok := c.Questions(id + "#" + section); ok && len(q) > 0 {
					add(&i, id+"#"+section)
				}
			}
		}
		for _, id := range lists {
			if slices.Contains(p.Lists[id].Items, i.ID) {
				add(&i, id)
			}
		}
		if len(refs) > 0 && len(i.Checklists)+len(i.Criteria)+len(i.Metrics) == 0 {
			continue // its questions are now asked under another item
		}
		c.Items = append(c.Items, i)
	}
	c.Items = mergeByID(c.Items, p.Items, func(i AuditItem) string { return i.ID })
	// Every question of the organisation has to count somewhere.
	for _, id := range lists {
		asked := map[string]bool{}
		first := -1
		for n, i := range c.Items {
			for _, ref := range i.Checklists {
				if name, _, _ := strings.Cut(ref, "#"); name != id {
					continue
				}
				if first < 0 {
					first = n
				}
				_, questions, _ := c.Questions(ref)
				for _, q := range questions {
					asked[q.ID] = true
				}
			}
		}
		if first < 0 {
			c.Items = append(c.Items, AuditItem{ID: slug(id), Name: p.Lists[id].Name, Kind: "document", Area: "docs", Required: true, Checklists: []string{id}})
			continue
		}
		if len(asked) < len(c.Checklists[id].Items) {
			i := &c.Items[first]
			i.Checklists = slices.DeleteFunc(slices.Clone(i.Checklists), func(ref string) bool { name, _, _ := strings.Cut(ref, "#"); return name == id })
			for _, q := range c.Checklists[id].Items {
				if other := slices.ContainsFunc(c.Items, func(o AuditItem) bool { return o.ID != i.ID && c.asks(o, id, q.ID) }); !other {
					ref := id
					if q.Section != "" {
						ref += "#" + q.Section
					}
					add(i, ref)
				}
			}
			if slices.Contains(i.Checklists, id) { // the whole list, sections included
				i.Checklists = slices.DeleteFunc(i.Checklists, func(ref string) bool { return strings.HasPrefix(ref, id+"#") })
			}
		}
	}
}

func (c Criteria) asks(i AuditItem, list, question string) bool {
	for _, ref := range i.Checklists {
		if id, _, _ := strings.Cut(ref, "#"); id == list {
			if _, questions, _ := c.Questions(ref); slices.ContainsFunc(questions, func(q ChecklistItem) bool { return q.ID == question }) {
				return true
			}
		}
	}
	return false
}

func (p *Pack) forms(c *Criteria, templates map[string]formTemplate, broken map[string]bool) {
	base := builtinCriteria().Forms
	gone := map[string]bool{}
	for i := range p.Files {
		if f := &p.Files[i]; f.active() && f.Role == "form" && !broken[f.ID] && templates[f.ID].raw != nil {
			for _, id := range f.Replaces {
				gone[id] = true
			}
		}
	}
	for _, f := range base {
		used := slices.ContainsFunc(f.Checklists, func(id string) bool { _, ok := c.Checklists[id]; return ok })
		if !gone[f.ID] && (len(f.Checklists) == 0 || used) {
			c.Forms = append(c.Forms, f)
		}
	}
	taken := map[string]bool{}
	for _, f := range c.Forms {
		taken[f.ID], taken[strings.ToLower(f.Output)] = true, true
	}
	unique := func(name string) string {
		ext := path.Ext(name)
		out := name
		for n := 2; taken[strings.ToLower(out)]; n++ {
			out = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
		}
		taken[strings.ToLower(out)] = true
		return out
	}
	for i := range p.Files {
		f := &p.Files[i]
		if !f.active() {
			continue
		}
		t := templates[f.ID]
		ext := path.Ext(f.Source)
		name := strings.TrimSuffix(path.Base(f.File), path.Ext(f.File))
		if broken[f.ID] || t.raw == nil {
			c.Forms = append(c.Forms, FormSpec{ID: unique(f.ID + "-blank"), Name: f.Name, Kind: "blank", File: templatesFolder + "/" + f.ID + path.Ext(f.File), Output: unique(blankFolder + "/" + path.Base(f.File)), Blank: []string{"cả biểu mẫu"}, Confidential: f.Secret, When: f.When})
			if t.raw == nil || f.Role == "form" {
				continue
			}
		}
		spec := FormSpec{ID: f.ID, Name: f.Name, Kind: strings.TrimPrefix(ext, "."), File: templatesFolder + "/" + f.ID + ext, Each: f.Each, Items: f.Items, When: f.When, Blank: t.blanks, Confidential: f.Secret}
		if spec.Kind == "xlsm" {
			spec.Kind = "xlsx"
		}
		folder := ""
		old := slices.IndexFunc(base, func(b FormSpec) bool { return slices.Contains(f.Replaces, b.ID) })
		if f.Role == "checklist" {
			spec.Kind = "checklist"
			for _, l := range t.lists {
				spec.Checklists = append(spec.Checklists, l.ID)
			}
			replaced := p.Lists[spec.Checklists[0]].Replaces
			old = slices.IndexFunc(base, func(b FormSpec) bool {
				return len(b.Checklists) > 0 && slices.ContainsFunc(replaced, func(id string) bool { return slices.Contains(b.Checklists, id) })
			})
			folder = "04-checklist"
			if broken[f.ID] {
				spec.File, spec.Blank = "", nil
				ext = ".xlsx"
			}
		}
		if old >= 0 {
			b := base[old]
			if f.Role == "form" {
				spec.ID = b.ID // it is the same paper, so what the tool does for it goes on
			}
			spec.Name, spec.Each, spec.Confidential = cmp.Or(spec.Name, b.Name), cmp.Or(spec.Each, b.Each), spec.Confidential || b.Confidential
			if len(spec.Items) == 0 {
				spec.Items = b.Items
			}
			if folder = path.Dir(b.Output); folder == "." {
				folder = ""
			}
			if folder == "" { // papers at the top keep their place in the order
				if number, _, ok := strings.Cut(path.Base(b.Output), "-"); ok && isNumber(number) && !strings.HasPrefix(name, number) {
					name = number + "-" + name
				}
			}
		}
		// A form is confidential when everything it reports is.
		if applicable := spec.about(*c); len(applicable) > 0 && !slices.ContainsFunc(applicable, func(i AuditItem) bool { return !i.Confidential }) {
			spec.Confidential = true
		}
		if spec.Each == "subject" {
			name = "{subject}"
		}
		spec.ID, spec.Output = unique(spec.ID), unique(cmp.Or(f.Output, path.Join(folder, name+ext)))
		c.Forms = append(c.Forms, spec)
	}
}

func (f FormSpec) about(c Criteria) []AuditItem {
	ids, _ := c.itemsOfForm(f, c.Items)
	var out []AuditItem
	for _, id := range ids {
		i, _ := c.Item(id)
		out = append(out, i)
	}
	return out
}

// template puts marks into a copy of a form. Places are those of this version of the file.
func (p *Pack) template(f *PackFile) (formTemplate, error) {
	raw, err := os.ReadFile(p.path(filepath.FromSlash(f.Source)))
	if err != nil {
		return formTemplate{}, err
	}
	var t formTemplate
	if hasExt(f.Source, ".docx") {
		t, err = p.wordTemplate(f, raw)
	} else {
		t, err = p.sheetTemplate(f, raw)
	}
	if err != nil {
		return t, err
	}
	slices.Sort(t.blanks)
	t.blanks = slices.Compact(t.blanks)
	if n := len(t.blanks); n > maxBlanks {
		t.blanks = append(t.blanks[:maxBlanks], fmt.Sprintf("và %d ô khác", n-maxBlanks))
	}
	return t, nil
}

// unknownMarks takes the meaning away from slots that name an item, checklist or document
// type this pack does not have, so one of them does not cost the whole form.
func (p *Pack) unknownMarks(c Criteria) []ProbeProblem {
	var out []ProbeProblem
	d := formSample(c)
	for i := range p.Files {
		f := &p.Files[i]
		if !f.active() {
			continue
		}
		f.unknown = map[string]bool{}
		for _, b := range f.Bindings {
			if b.Use != "field" || strings.HasPrefix(b.Target, ".") || strings.Contains(b.Target, " .") {
				continue
			}
			if _, err := d.valueOf(b.Target, nil); err != nil {
				f.unknown[b.Slot] = true
				out = append(out, ProbeProblem{File: f.ID, Slot: b.Slot, Rule: "unbound", Detail: err.Error(), Warning: true})
			}
		}
	}
	return out
}

// markOf is the text to write into a slot, and whether the slot is left for a person.
func (f *PackFile) markOf(s Slot) (mark string, person bool) {
	b, ok := bindingOf(f.Bindings, s.ID)
	switch {
	case !ok || f.unknown[s.ID]:
		return "", true
	case b.Use == "field":
		return "{{" + b.Target + "}}", false
	case b.Use == "text":
		return "{{text " + b.Target + "}}", false
	}
	return "", b.Use != "keep"
}

// kept reports whether a slot shows fixed text of the form.
func (f *PackFile) kept(s Slot) bool {
	b, ok := bindingOf(f.Bindings, s.ID)
	return ok && b.Use == "keep"
}

// repeats returns the list a table runs over.
func (f *PackFile) repeats(table string) string {
	b, ok := bindingOf(f.Bindings, table)
	if !ok || b.Use != "repeat" || !slices.ContainsFunc(f.Slots, func(s Slot) bool {
		m, _ := f.markOf(s)
		return s.Kind == "column" && s.Table == table && m != ""
	}) {
		return ""
	}
	return b.Target
}

func (f *PackFile) blankName(s Slot) string {
	name := strings.Trim(strings.TrimSpace(sampleText.ReplaceAllString(s.Label, " ")), " :.")
	if len([]rune(name)) < 2 {
		name = strings.Trim(s.Label+" ("+s.Context+")", " .…")
	}
	return clip(name, 80)
}

type rowShift struct{ from, by int } // rows from "from" on move by "by"

func shifted(row int, shifts []rowShift) int {
	at := row
	for _, s := range shifts {
		if row >= s.from {
			at += s.by
		}
	}
	return at
}

func (p *Pack) sheetTemplate(f *PackFile, raw []byte) (formTemplate, error) {
	var t formTemplate
	x, err := openXLSX(raw)
	if err != nil {
		return t, err
	}
	defer x.Close()
	shifts := map[string][]rowShift{}
	for _, s := range f.Slots {
		sheet, cell, ok := cutPlace(s.Place)
		if !ok {
			return t, fmt.Errorf("slot %s has no place", s.ID)
		}
		switch s.Kind {
		case "label", "placeholder":
			mark, person := f.markOf(s)
			if person {
				t.blanks = append(t.blanks, f.blankName(s))
			}
			if f.kept(s) {
				continue
			}
			text := mark
			if s.Kind == "placeholder" {
				old, err := x.GetCellValue(sheet, cell)
				if err != nil {
					return t, err
				}
				text = replaceSample(old, mark, "")
			}
			if err := setText(x, sheet, cell, text); err != nil {
				return t, err
			}
		case "table":
			list := f.repeats(s.ID)
			if list == "" {
				if !f.asks(s.ID) && !f.kept(s) {
					t.blanks = append(t.blanks, "Bảng "+f.blankName(s))
				}
				continue
			}
			moved, err := f.repeatSheetRow(x, s, list)
			if err != nil {
				return t, err
			}
			shifts[sheet] = append(shifts[sheet], moved...)
		}
	}
	// Rows move only now, from the bottom up, so every place above was still valid.
	for sheet, list := range shifts {
		slices.SortFunc(list, func(a, b rowShift) int { return cmp.Compare(b.from, a.from) })
		for _, s := range list {
			if s.by > 0 {
				if err := x.InsertRows(sheet, s.from, s.by); err != nil {
					return t, err
				}
				continue
			}
			for range -s.by {
				if err := x.RemoveRow(sheet, s.from+s.by); err != nil {
					return t, err
				}
			}
		}
	}
	if t.lists, err = p.lists(f, shifts); err != nil {
		return t, err
	}
	if err := f.insertedMarks(x, shifts); err != nil {
		return t, err
	}
	t.raw, err = saveXLSX(x)
	return t, err
}

func cutPlace(place string) (sheet, cell string, ok bool) {
	i := strings.LastIndex(place, "!")
	if i < 0 {
		return "", "", false
	}
	return place[:i], place[i+1:], true
}

// replaceSample writes mark over the first sample text and other over the rest.
func replaceSample(text, mark, other string) string {
	first := true
	return sampleText.ReplaceAllStringFunc(text, func(string) string {
		if first && mark != "" {
			first = false
			return mark
		}
		return other
	})
}

// rowMarks returns what goes into the repeated row by column.
func (f *PackFile) rowMarks(table, list string, columnOf func(Slot) int) map[int]string {
	out := map[int]string{}
	first := -1
	for _, s := range f.Slots {
		if s.Kind != "column" || s.Table != table || f.kept(s) {
			continue
		}
		mark, _ := f.markOf(s)
		c := columnOf(s)
		out[c] = mark
		if mark != "" && (first < 0 || c < first) {
			first = c
		}
	}
	if first >= 0 {
		out[first] = "{{#" + list + "}}" + out[first]
	}
	return out
}

func sheetColumn(s Slot) int {
	_, cell, _ := cutPlace(s.Place)
	c, _, _ := excelize.CellNameToCoordinates(cell)
	return c - 1
}

// repeatSheetRow writes the marks into the first row below the header and drops the other
// sample rows.
func (f *PackFile) repeatSheetRow(x *excelize.File, table Slot, list string) ([]rowShift, error) {
	sheet, first, last, err := f.sheetRows(x, table)
	if err != nil {
		return nil, err
	}
	if last < first {
		if last == noRoom { // insertedMarks fills the new row
			return []rowShift{{first, 1}}, nil
		}
	}
	for c, mark := range f.rowMarks(table.ID, list, sheetColumn) {
		cell := cellName(c, first)
		if fx, _ := x.GetCellFormula(sheet, cell); fx != "" && strings.TrimPrefix(mark, "{{#"+list+"}}") == "" {
			continue
		}
		if err := setText(x, sheet, cell, mark); err != nil {
			return nil, err
		}
	}
	if last > first {
		return []rowShift{{last + 1, first - last}}, nil
	}
	return nil, nil
}

const noRoom = -1

// sheetRows returns the first and last sample row of a table. last is noRoom when the row
// below the header belongs to something else.
func (f *PackFile) sheetRows(x *excelize.File, table Slot) (sheet string, first, last int, err error) {
	sheet, cell, _ := cutPlace(table.Place)
	_, header, err := excelize.CellNameToCoordinates(cell)
	if err != nil {
		return "", 0, 0, err
	}
	g, err := readGrid(x, sheet)
	if err != nil {
		return "", 0, 0, err
	}
	s := sheetScan{f: x, g: g, merges: mergedCells(x, sheet)}
	first = s.firstRow(header)
	last = g.tableEnd(first-1, len(g.rows))
	if last < first {
		if first <= len(g.rows) && slices.ContainsFunc(g.rows[first-1], func(v string) bool { return strings.TrimSpace(v) != "" }) {
			return sheet, first, noRoom, nil
		}
	}
	return sheet, first, last, nil
}

// insertedMarks writes the marks of the tables that got a new row.
func (f *PackFile) insertedMarks(x *excelize.File, shifts map[string][]rowShift) error {
	for _, s := range f.Slots {
		list := ""
		if s.Kind == "table" {
			list = f.repeats(s.ID)
		}
		if list == "" {
			continue
		}
		sheet, cell, _ := cutPlace(s.Place)
		_, header, err := excelize.CellNameToCoordinates(cell)
		if err != nil {
			return err
		}
		moved := s
		moved.Place = sheet + "!A" + strconv.Itoa(shifted(header, shifts[sheet]))
		_, first, _, err := f.sheetRows(x, moved)
		if err != nil {
			return err
		}
		if row, err := x.GetRows(sheet); err != nil || first <= len(row) && strings.Contains(strings.Join(row[first-1], ""), "{{#") {
			continue
		}
		for c, mark := range f.rowMarks(s.ID, list, sheetColumn) {
			if err := setText(x, sheet, cellName(c, first), mark); err != nil {
				return err
			}
		}
	}
	return nil
}

var (
	naWords      = regexp.MustCompile(`^(n a|na|không áp dụng|not applicable)$`)
	openWords    = regexp.MustCompile(`^(chưa .*|pending|untested|not (run|tested|reviewed))$`)
	failingWords = regexp.MustCompile(`^(không( .*)?|no|fail(ed)?|non compliant|chưa đạt)$`)
	passingWords = regexp.MustCompile(`^(có|đạt|yes|pass(ed)?|ok|compliant|đáp ứng)$`)
)

// statusWords reads the choices of a result column.
func statusWords(options []string) map[string]string {
	out := map[string]string{}
	for _, o := range options {
		status := ""
		switch n := normalize(o); {
		case naWords.MatchString(n):
			status = StatusNotApplicable
		case n != "chưa đạt" && openWords.MatchString(n):
			status = StatusNotAssessed
		case failingWords.MatchString(n):
			status = StatusFail
		case passingWords.MatchString(n):
			status = StatusPass
		}
		if status != "" && out[status] == "" {
			out[status] = o
		}
	}
	return out
}

// lists turns the questions of a file into checklists.
func (p *Pack) lists(f *PackFile, shifts map[string][]rowShift) ([]Checklist, error) {
	var out []Checklist
	at := map[string]int{}
	slots := indexSlots(f.Slots)
	for _, s := range f.Slots {
		b, ok := bindingOf(f.Bindings, s.ID)
		if s.Kind != "question" || !ok || f.Role != "checklist" {
			continue
		}
		sheet, cell, _ := cutPlace(s.Place)
		_, row, err := excelize.CellNameToCoordinates(cell)
		if err != nil {
			return nil, err
		}
		id, number, _ := strings.Cut(b.Target, "/")
		n, known := at[id]
		if !known {
			n = len(out)
			at[id] = n
			_, header, _ := cutPlace(slots[s.Table].Place)
			_, headerRow, err := excelize.CellNameToCoordinates(header)
			if err != nil {
				return nil, err
			}
			form := ChecklistForm{Sheet: sheet, HeaderRow: shifted(headerRow, shifts[sheet]), Columns: map[string]string{}}
			for _, c := range f.Slots {
				cb, ok := bindingOf(f.Bindings, c.ID)
				if c.Kind != "column" || c.Table != s.Table || !ok || cb.Use != "answer" {
					continue
				}
				form.Columns[cb.Target] = columnName(sheetColumn(c))
				if role, _, _ := strings.Cut(cb.Target, "@"); role == "result" {
					if words := statusWords(c.Options); len(words) > 0 {
						form.Labels = words
					}
				}
			}
			out = append(out, Checklist{ID: id, Name: p.Lists[id].Name, Form: form})
		}
		q := ChecklistItem{}
		if s.Ask != nil {
			q = *s.Ask
		}
		q.ID, q.Section, q.Text, q.Row = number, s.Context, s.Label, shifted(row, shifts[sheet])
		if note, ok := p.Questions[b.Target]; ok {
			q.Auto, q.Expect, q.WhenAnswer, q.When, q.DocTypes, q.Inherit, q.PerSystem = note.Auto, note.Expect, note.WhenAnswer, note.When, note.DocTypes, note.Inherit, note.PerSystem
			if note.Optional != nil {
				q.Optional = *note.Optional
			}
		}
		out[n].Items = append(out[n].Items, q)
	}
	for i := range out { // a question that is gone cannot be a condition any more
		for j := range out[i].Items {
			for other := range out[i].Items[j].WhenAnswer {
				if _, ok := out[i].Item(other); !ok {
					out[i].Items[j].WhenAnswer = nil
				}
			}
		}
	}
	return out, nil
}

var wordPlace = regexp.MustCompile(`^(.+)#(?:p(\d+)@(\d+)-(\d+)|t(\d+)(?:r(\d+))?(?:c(\d+))?)$`)

func (p *Pack) wordTemplate(f *PackFile, raw []byte) (formTemplate, error) {
	var t formTemplate
	out, err := editDOCX(raw, func(part string, root *xmlNode) error {
		part = strings.TrimSuffix(strings.TrimPrefix(part, "word/"), ".xml")
		paragraphs, tables := numberNodes(root)
		paragraph, table := map[int]*xmlNode{}, map[int]*xmlNode{}
		for n, i := range paragraphs {
			paragraph[i] = n
		}
		for n, i := range tables {
			table[i] = n
		}
		type spot struct {
			slot     Slot
			from, to int
		}
		spots := map[int][]spot{}
		for _, s := range f.Slots {
			m := wordPlace.FindStringSubmatch(s.Place)
			if m == nil || m[1] != part {
				continue
			}
			num := func(i int) int { n, _ := strconv.Atoi(m[i]); return n }
			mark, person := f.markOf(s)
			switch {
			case s.Kind == "label" || s.Kind == "placeholder":
				if person {
					t.blanks = append(t.blanks, f.blankName(s))
				}
				if !f.kept(s) {
					spots[num(2)] = append(spots[num(2)], spot{s, num(3), num(4)})
				}
			case s.Kind == "cell":
				if s.Table != "" && f.repeats(s.Table) != "" {
					continue
				}
				if b, ok := bindingOf(f.Bindings, s.Table); s.Table != "" && ok && (b.Use == "keep" || b.Use == "human") {
					if _, own := bindingOf(f.Bindings, s.ID); !own {
						continue
					}
				}
				if person {
					title, _, _ := strings.Cut(s.Context, " / ")
					t.blanks = append(t.blanks, strings.Trim(f.blankName(s)+": "+title, " :"))
				}
				if f.kept(s) {
					continue
				}
				rows := table[num(5)].wordRows()
				if num(6) < 1 || num(6) > len(rows) {
					return fmt.Errorf("%s is not in the file", s.Place)
				}
				c, ok := rows[num(6)-1].at(num(7) - 1)
				if !ok {
					return fmt.Errorf("%s is not in the file", s.Place)
				}
				if mark == "" && s.Kind == "cell" && !s.Prefilled && !sampleText.MatchString(c.text) {
					continue
				}
				c.node.setCell(mark)
			case s.Kind == "signature":
				t.blanks = append(t.blanks, "signatures")
			case s.Kind == "table":
				list := f.repeats(s.ID)
				if list == "" {
					if b, ok := bindingOf(f.Bindings, s.ID); ok && b.Use == "human" || !ok && !f.fixedRows(s.ID) {
						t.blanks = append(t.blanks, "Bảng "+f.blankName(s))
					}
					continue
				}
				if err := f.repeatWordRow(table[num(5)], s, list); err != nil {
					return err
				}
			}
		}
		for i, list := range spots {
			slices.SortFunc(list, func(a, b spot) int { return cmp.Compare(b.from, a.from) })
			pieces := paragraph[i].pieces()
			texts := make([]string, len(pieces))
			for j, x := range pieces {
				texts[j] = x.text()
			}
			before := slices.Clone(texts)
			for _, x := range list {
				mark, _ := f.markOf(x.slot)
				switch {
				case x.from == x.to && mark == "":
				case x.from == x.to:
					texts[len(texts)-1] += " " + mark
				case mark == "" && !strings.ContainsAny(x.slot.Value[:1], "<["): // dots are for writing on
				default:
					replaceSpan(pieces, texts, x.from, x.to, cmp.Or(mark, blankSpace))
				}
			}
			for j, x := range pieces {
				if texts[j] != before[j] {
					x.setMarked(texts[j])
				}
			}
		}
		return nil
	})
	t.raw = out
	return t, err
}

// setCell makes text the whole content of a table cell, in the style of what was there.
func (n *xmlNode) setCell(text string) {
	first := true
	n.walk(func(x *xmlNode) bool {
		if x.name != "p" {
			return true
		}
		pieces := x.pieces()
		if first && len(pieces) == 0 {
			x.addRun(text)
			first = false
			return false
		}
		for _, p := range pieces {
			if first {
				p.setMarked(text)
				first = false
			} else {
				p.setMarked("")
			}
		}
		return false
	})
}

var runProperties = regexp.MustCompile(`(?s)<(?:[\w.-]+:)?rPr\b.*</(?:[\w.-]+:)?rPr>`)

// addRun writes text into an empty paragraph, with the character style of its end mark.
func (n *xmlNode) addRun(text string) {
	if text == "" {
		return
	}
	prefix := string(tagName.FindSubmatch(n.open)[1])
	if open, ok := bytes.CutSuffix(n.open, []byte("/>")); ok {
		n.open, n.close = append(slices.Clone(open), '>'), fmt.Appendf(nil, "</%sp>", prefix)
	}
	style := ""
	for _, k := range n.kids {
		if k.name == "pPr" {
			var b bytes.Buffer
			k.write(&b)
			style = string(runProperties.Find(b.Bytes()))
		}
	}
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(text))
	n.kids = append(n.kids, &xmlNode{name: "r", open: fmt.Appendf(nil, "<%sr>%s", prefix, style), close: fmt.Appendf(nil, "</%sr>", prefix),
		kids: []*xmlNode{{name: "t", open: fmt.Appendf(nil, `<%st xml:space="preserve">`, prefix), kids: []*xmlNode{{open: b.Bytes()}}, close: fmt.Appendf(nil, "</%st>", prefix)}}})
}

var errNoRow = errors.New("the table has no row to repeat")

func (f *PackFile) repeatWordRow(n *xmlNode, table Slot, list string) error {
	rows := n.wordRows()
	header := wordHeader(rows)
	if header == 0 {
		return errNoRow
	}
	last := header
	for last < len(rows) && !summaryRow.MatchString(normalize(rows[last].text())) {
		last++
	}
	marks := f.rowMarks(table.ID, list, func(s Slot) int {
		m := wordPlace.FindStringSubmatch(s.Place)
		c, _ := strconv.Atoi(m[7])
		return c - 1
	})
	var row wordRow
	if last > header {
		row = rows[header]
	} else { // nothing below the header: a copy of it becomes the row
		c := rows[header-1].node.clone()
		n.insertAfter(rows[header-1].node, c)
		row = (&xmlNode{kids: []*xmlNode{c}}).wordRows()[0]
	}
	if len(row.cells) < len(marks) {
		return errNoRow
	}
	for _, c := range row.cells {
		mark, ok := marks[c.col]
		if ok || last == header {
			c.node.setCell(mark)
		}
	}
	for _, r := range rows[min(header+1, last):last] {
		n.remove(r.node)
	}
	return nil
}

func (r wordRow) text() string {
	for _, c := range r.cells {
		if c.text != "" {
			return c.text
		}
	}
	return ""
}

func (n *xmlNode) remove(x *xmlNode) {
	n.kids = slices.DeleteFunc(n.kids, func(k *xmlNode) bool { return k == x })
	for _, k := range n.kids {
		k.remove(x)
	}
}

func (n *xmlNode) insertAfter(x, added *xmlNode) {
	if i := slices.Index(n.kids, x); i >= 0 {
		n.kids = slices.Insert(n.kids, i+1, added)
		return
	}
	for _, k := range n.kids {
		k.insertAfter(x, added)
	}
}
