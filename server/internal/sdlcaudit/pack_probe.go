package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// trials are the sets of made-up data every form is filled with.
var trials = []string{"mixed", "open", "long"}

const longList = 30

// probe fills a form three times, reads the result like a new form and compares.
func (p *Pack) probe(f *PackFile, t formTemplate, c Criteria) []ProbeProblem {
	var out []ProbeProblem
	seen := map[string]bool{}
	say := func(rule, slot, detail string, warning bool) {
		if key := rule + "/" + slot; !seen[key] {
			seen[key] = true
			out = append(out, ProbeProblem{File: f.ID, Slot: slot, Rule: rule, Detail: detail, Warning: warning})
		}
	}
	raw, err := p.original(f)
	if err != nil {
		say("unreadable", "", err.Error(), false)
		return out
	}
	base := formSample(c)
	if !f.Secret {
		delete(base, "restricted")
	}
	for _, trial := range trials {
		data := trialData(base, trial, "").(FormData)
		var filled []byte
		var warnings []FormWarning
		var answers []Answer
		switch {
		case f.Role == "checklist":
			answers = trialAnswers(t.lists, trial)
			filled, warnings, err = FillChecklist(t.raw, t.lists, answers, data, nil)
		case hasExt(f.Source, ".docx"):
			filled, warnings, err = FillDOCX(t.raw, data)
		default:
			filled, warnings, err = FillXLSX(t.raw, data)
		}
		if err != nil {
			say("unreadable", "", err.Error(), false)
			return out
		}
		for _, w := range warnings {
			if strings.HasPrefix(w.Message, "the formula ") {
				say("formula", "", w.Place+": "+w.Message, true)
			}
		}
		after, err := scanBytes(f.Source, filled)
		if err != nil {
			say("unreadable", "", err.Error(), false)
			return out
		}
		texts, err := allTexts(f.Source, filled, nil)
		if err != nil {
			say("unreadable", "", err.Error(), false)
			return out
		}
		if !hasExt(f.Source, ".docx") {
			if err := f.readFirstRows(filled, after); err != nil {
				say("unreadable", "", err.Error(), false)
				return out
			}
		}
		for _, x := range f.misplaced(after, texts, data) {
			say("misplaced", x.Slot, x.Detail, false)
		}
		if f.Role == "checklist" {
			for _, x := range wrongAnswers(raw, filled, after, t.lists, answers) {
				say(x.Rule, x.Slot, x.Detail, false)
			}
		}
		fixed, err := allTexts(f.Source, raw, f)
		if err != nil {
			say("unreadable", "", err.Error(), false)
			return out
		}
		for text, n := range fixed {
			if texts[text] < n {
				say("touched", "", fmt.Sprintf("the text %q of the form is gone", clip(text, 80)), false)
			}
		}
	}
	var open []string
	for _, s := range f.Slots {
		if f.open(s, "") {
			if b, ok := bindingOf(f.Bindings, s.ID); !ok || b.Use == "" {
				open = append(open, f.blankName(s))
			}
		}
	}
	if len(open) > 0 {
		say("unbound", "", fmt.Sprintf("%d slots have no meaning: %s", len(open), clip(strings.Join(open, "; "), 300)), true)
	}
	return out
}

func scanBytes(name string, raw []byte) ([]Slot, error) {
	scan := scanXLSX
	if hasExt(name, ".docx") {
		scan = scanDOCX
	}
	slots, err := scan(raw)
	identify(slots)
	return slots, err
}

// codeFields hold words the marks understand, so a trial keeps them.
var codeFields = []string{"status", "id", "type", "state", "verdict_code", "severity_code"}

// trialData gives every text its own value, so that one in the wrong place is noticed.
func trialData(v any, trial, at string) any {
	switch v := v.(type) {
	case FormData:
		out := FormData{}
		for k, x := range v {
			if s, ok := x.(string); ok && slices.Contains(codeFields, k) {
				out[k] = s
				if k == "status" && slices.Contains(worstFirst, s) {
					out[k] = map[string]string{"open": StatusNotAssessed, "long": StatusFail}[trial]
					if trial == "mixed" {
						out[k] = []string{StatusPass, StatusFail}[len(at)%2]
					}
				}
				continue
			}
			out[k] = trialData(x, trial, at+"."+k)
		}
		return out
	case []FormData:
		out := []FormData{}
		for i, e := range v {
			out = append(out, trialData(e, trial, fmt.Sprintf("%s%d", at, i)).(FormData))
		}
		for i := len(out); trial == "long" && len(v) > 0 && i < longList; i++ {
			out = append(out, trialData(v[0], trial, fmt.Sprintf("%s%d", at, i)).(FormData))
		}
		return out
	case string:
		value := "Giá trị " + strings.TrimPrefix(at, ".")
		if trial == "long" {
			value += strings.Repeat(" và một đoạn chữ dài", 15)
		}
		return value
	}
	return v
}

func trialAnswers(lists []Checklist, trial string) []Answer {
	var out []Answer
	for _, l := range lists {
		subjects := columnSubjects(l.Form.Columns)
		if len(subjects) == 0 {
			subjects = []string{""}
		}
		for i, q := range l.Items {
			for _, s := range subjects {
				a := Answer{Checklist: l.ID, Item: q.ID, Subject: s, Status: StatusNotAssessed}
				switch {
				case trial == "open":
				case trial == "long" || i%3 == 1:
					a.Status, a.Value, a.FindingID, a.Reason, a.Where = StatusFail, "no", "F-"+strconv.Itoa(i+1), "Lý do", "Mục "+strconv.Itoa(i+1)
					if trial == "long" {
						a.Reason = strings.Repeat("Lý do dài. ", 30)
					}
				case i%3 == 0:
					a.Status, a.Value = StatusPass, "yes"
				default:
					a.Status, a.Reason = StatusNotApplicable, "Ngoài phạm vi"
				}
				out = append(out, a)
			}
		}
	}
	return out
}

// misplaced compares every bound value with the slot of the same text in the filled file.
func (f *PackFile) misplaced(after []Slot, texts map[string]int, data FormData) []ProbeProblem {
	var out []ProbeProblem
	now := indexSlots(after)
	for _, s := range f.Slots {
		b, ok := bindingOf(f.Bindings, s.ID)
		if !ok || b.Use != "field" && b.Use != "text" || f.unknown[s.ID] {
			continue
		}
		mark, _ := f.markOf(s)
		var row FormData
		if s.Kind == "column" {
			list := f.repeats(s.Table)
			if list == "" {
				continue
			}
			elements, err := data.elements(list)
			if err != nil || len(elements) == 0 {
				continue
			}
			row = numbered(elements[0], 0)
		} else if s.Table != "" && f.repeats(s.Table) != "" {
			continue
		}
		v, err := data.valueOf(strings.Trim(mark, "{}"), row)
		if err != nil {
			out = append(out, ProbeProblem{Slot: s.ID, Detail: err.Error()})
			continue
		}
		want := textOf(v)
		if found, ok := now[s.ID]; ok && found.Kind != "placeholder" {
			if found.Value != label(want) {
				out = append(out, ProbeProblem{Slot: s.ID, Detail: fmt.Sprintf("%q shows %q and should show %q", s.Label, clip(found.Value, 60), clip(want, 60))})
			}
			continue
		}
		if !holds(texts, want) {
			out = append(out, ProbeProblem{Slot: s.ID, Detail: fmt.Sprintf("the value of %q is not in the filled form", s.Label)})
		}
	}
	return out
}

// readFirstRows gives the columns of repeating tables the value below their title. The scan
// leaves it out when long made-up texts make a table look like a list of questions.
func (f *PackFile) readFirstRows(filled []byte, after []Slot) error {
	x, err := openXLSX(filled)
	if err != nil {
		return err
	}
	defer x.Close()
	tables := indexSlots(after)
	for i, s := range after {
		if s.Kind != "column" || f.repeats(s.Table) == "" {
			continue
		}
		table, ok := tables[s.Table]
		if !ok {
			continue
		}
		sheet, first, _, err := f.sheetRows(x, table)
		if err != nil {
			return err
		}
		v, err := x.GetCellValue(sheet, cellName(sheetColumn(s), first))
		if err != nil {
			return err
		}
		after[i].Value = label(v)
	}
	return nil
}

func holds(texts map[string]int, value string) bool {
	value = strings.Join(strings.Fields(value), " ")
	for t := range texts {
		if strings.Contains(t, value) {
			return true
		}
	}
	return false
}

// wrongAnswers reads the answers back by the title of each column, not by what the column
// was bound to. That is how a swapped yes and no shows.
func wrongAnswers(raw, filled []byte, after []Slot, lists []Checklist, answers []Answer) []ProbeProblem {
	var out []ProbeProblem
	x, err := openXLSX(filled)
	if err != nil {
		return []ProbeProblem{{Rule: "unreadable", Detail: err.Error()}}
	}
	defer x.Close()
	before, err := openXLSX(raw)
	if err != nil {
		return []ProbeProblem{{Rule: "unreadable", Detail: err.Error()}}
	}
	defer before.Close()
	columns := map[string]map[string]Slot{} // table -> role by title
	for _, s := range after {
		if role := headerRole(s.Label); s.Kind == "column" && slices.Contains([]string{"yes", "no", "na", "pending"}, role) {
			if columns[s.Table] == nil {
				columns[s.Table] = map[string]Slot{}
			}
			if _, twice := columns[s.Table][role]; !twice {
				columns[s.Table][role] = s
			}
		}
	}
	rows := map[string][]Slot{} // question text -> its places
	for _, s := range after {
		if s.Kind == "question" {
			rows[s.Label] = append(rows[s.Label], s)
		}
	}
	status := map[string]Answer{}
	for _, a := range answers {
		if a.Subject == "" {
			status[a.Checklist+"/"+a.Item] = a
		}
	}
	wants := map[string]string{StatusPass: "yes", StatusFail: "no", StatusNotApplicable: "na", StatusNotAssessed: "pending"}
	for _, l := range lists {
		for _, q := range l.Items {
			a, ok := status[l.ID+"/"+q.ID]
			places := rows[q.Text]
			if !ok || len(places) == 0 {
				if ok {
					out = append(out, ProbeProblem{Rule: "touched", Slot: q.ID, Detail: fmt.Sprintf("the question %q is gone", clip(q.Text, 80))})
				}
				continue
			}
			n := max(slices.IndexFunc(places, func(s Slot) bool { return s.Context == q.Section }), 0)
			at := places[n]
			rows[q.Text] = slices.Delete(places, n, n+1)
			sheet, cell, _ := cutPlace(at.Place)
			_, row, _ := excelize.CellNameToCoordinates(cell)
			for role, c := range columns[at.Table] {
				name := cellName(sheetColumn(c), row)
				if fx, _ := x.GetCellFormula(sheet, name); fx != "" {
					continue
				}
				v, _ := x.GetCellValue(sheet, name)
				want := wants[a.Status] == role
				if strings.TrimSpace(v) != "" == want {
					continue
				}
				rule, detail := "misplaced", fmt.Sprintf("%q is answered %s and column %q shows %q", clip(q.Text, 60), a.Status, c.Label, clip(v, 20))
				if old, _ := before.GetCellValue(sheet, name); old != "" && old == v && !want {
					rule = "stale"
				}
				out = append(out, ProbeProblem{Rule: rule, Slot: c.ID, Detail: detail})
			}
		}
	}
	return out
}

// allTexts counts the texts of a file. With f set, only those that filling must not change.
func allTexts(name string, raw []byte, f *PackFile) (map[string]int, error) {
	out := map[string]int{}
	count := func(t string) {
		if t = strings.Join(strings.Fields(t), " "); t != "" {
			out[t]++
		}
	}
	if hasExt(name, ".docx") {
		return out, wordTexts(raw, f, count)
	}
	x, err := openXLSX(raw)
	if err != nil {
		return nil, err
	}
	defer x.Close()
	skip := map[string]bool{}
	if f != nil {
		if skip, err = f.sheetPlaces(x); err != nil {
			return nil, err
		}
	}
	for _, sheet := range x.GetSheetList() {
		rows, err := x.GetRows(sheet)
		if err != nil {
			return nil, err
		}
		for r, row := range rows {
			for c, t := range row {
				place := sheet + "!" + cellName(c, r+1)
				if skip[place] || skip[sheet+"!"+strconv.Itoa(r+1)] {
					continue
				}
				if f != nil && strings.TrimSpace(t) != "" {
					if fx, _ := x.GetCellFormula(sheet, cellName(c, r+1)); fx != "" {
						continue
					}
				}
				count(t)
			}
		}
	}
	return out, nil
}

// sheetPlaces lists the cells, and whole rows, that filling may change.
func (f *PackFile) sheetPlaces(x *excelize.File) (map[string]bool, error) {
	out := map[string]bool{}
	for _, s := range f.Slots {
		sheet, cell, _ := cutPlace(s.Place)
		switch s.Kind {
		case "label", "placeholder":
			if !f.kept(s) {
				out[s.Place] = true
			}
		case "table":
			if f.repeats(s.ID) == "" {
				continue
			}
			_, first, last, err := f.sheetRows(x, s)
			if err != nil {
				return nil, err
			}
			for r := first; r <= last; r++ {
				out[sheet+"!"+strconv.Itoa(r)] = true
			}
		case "question":
			_, row, err := excelize.CellNameToCoordinates(cell)
			if err != nil {
				return nil, err
			}
			for _, c := range f.Slots {
				if b, ok := bindingOf(f.Bindings, c.ID); ok && c.Kind == "column" && c.Table == s.Table && b.Use == "answer" {
					out[sheet+"!"+cellName(sheetColumn(c), row)] = true
				}
			}
		}
	}
	return out, nil
}

func wordTexts(raw []byte, f *PackFile, count func(string)) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}
	for _, part := range zr.File {
		if !wordTextPart.MatchString(part.Name) {
			continue
		}
		body, ok := zipPart(zr, part.Name)
		if !ok {
			return errNotWord
		}
		root, err := parseXML(body)
		if err != nil {
			return err
		}
		skip := map[*xmlNode]bool{}
		if f != nil {
			f.wordPlaces(strings.TrimSuffix(strings.TrimPrefix(part.Name, "word/"), ".xml"), root, skip)
		}
		root.walk(func(n *xmlNode) bool {
			if skip[n] {
				return false
			}
			if n.name == "p" {
				count(n.paragraphText())
			}
			return true
		})
	}
	return nil
}

func (f *PackFile) wordPlaces(part string, root *xmlNode, skip map[*xmlNode]bool) {
	paragraphs, tables := numberNodes(root)
	paragraph, table := map[int]*xmlNode{}, map[int]*xmlNode{}
	for n, i := range paragraphs {
		paragraph[i] = n
	}
	for n, i := range tables {
		table[i] = n
	}
	for _, s := range f.Slots {
		m := wordPlace.FindStringSubmatch(s.Place)
		if m == nil || m[1] != part || f.kept(s) {
			continue
		}
		num := func(i int) int { n, _ := strconv.Atoi(m[i]); return n }
		switch s.Kind {
		case "label", "placeholder":
			skip[paragraph[num(2)]] = true
		case "cell":
			if rows := table[num(5)].wordRows(); num(6) >= 1 && num(6) <= len(rows) {
				if c, ok := rows[num(6)-1].at(num(7) - 1); ok {
					skip[c.node] = true
				}
			}
		case "table":
			if f.repeats(s.ID) == "" {
				continue
			}
			rows := table[num(5)].wordRows()
			for _, r := range rows[min(wordHeader(rows), len(rows)):] {
				if summaryRow.MatchString(normalize(r.text())) {
					break
				}
				skip[r.node] = true
			}
		}
	}
}

// original returns the readable file of a form.
func (p *Pack) original(f *PackFile) ([]byte, error) {
	if f.Unreadable != "" {
		return nil, errors.New(f.Unreadable)
	}
	return os.ReadFile(p.path(filepath.FromSlash(f.Source)))
}
