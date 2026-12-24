package sdlcaudit

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const notMentioned = "Tài liệu không nêu"

// FillChecklist writes the answers into the workbook the questions came from, or builds a
// workbook when there is none.
func FillChecklist(tpl []byte, lists []Checklist, answers []Answer, d FormData, header map[string]string) ([]byte, []FormWarning, error) {
	if tpl == nil {
		out, err := buildChecklist(lists, answers, d)
		return out, nil, err
	}
	f, err := openXLSX(tpl)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	// Marks first: an answer may quote text that looks like one.
	if err := fillMarks(f, d); err != nil {
		return nil, nil, err
	}
	var warnings []FormWarning
	for n, list := range lists {
		sheet := cmp.Or(list.Form.Sheet, f.GetSheetName(0))
		if i, err := f.GetSheetIndex(sheet); err != nil || i < 0 {
			return nil, nil, fmt.Errorf("the form has no sheet %q", sheet)
		}
		if n == 0 {
			for _, cell := range slices.Sorted(maps.Keys(header)) {
				if err := setMarked(f, sheet, cell, "{{"+header[cell]+"}}", d, nil); err != nil {
					return nil, nil, err
				}
			}
		}
		w, err := fillSheet(f, sheet, list, answers)
		if err != nil {
			return nil, nil, err
		}
		warnings = append(warnings, w...)
	}
	// Excel recomputes the totals when it opens the file, because their cached values are old.
	yes := true
	if err := f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &yes}); err != nil {
		return nil, nil, err
	}
	out, err := saveXLSX(f)
	return out, warnings, err
}

func fillSheet(f *excelize.File, sheet string, list Checklist, answers []Answer) ([]FormWarning, error) {
	g, err := readGrid(f, sheet)
	if err != nil {
		return nil, err
	}
	columns := list.Form.Columns
	if !slices.ContainsFunc(slices.Collect(maps.Keys(columns)), isAnswerColumn) {
		if columns, err = addAnswerColumns(f, g, list); err != nil {
			return nil, err
		}
	}
	by := map[string]Answer{}
	for _, a := range answers {
		if a.Checklist == list.ID {
			by[a.Item+"@"+a.Subject] = a
		}
	}
	var warnings []FormWarning
	for _, q := range list.Items {
		if q.Row == 0 {
			continue
		}
		cell := func(role string) string {
			if c := columns[role]; c != "" {
				return c + strconv.Itoa(q.Row)
			}
			return ""
		}
		for role := range columns {
			if c := cell(role); isAnswerColumn(role) && g.formulas[c] == "" {
				if err := f.SetCellValue(sheet, c, nil); err != nil {
					return nil, err
				}
			}
		}
		notes := []string{}
		for _, subject := range columnSubjects(columns) {
			at := func(role string) string {
				if subject != "" {
					role += "@" + subject
				}
				if c := cell(role); g.formulas[c] == "" {
					return c
				}
				return ""
			}
			a, ok := by[q.ID+"@"+subject]
			if !ok && q.PerSystem {
				a, ok = by[q.ID+"@"]
			}
			if !ok {
				a = Answer{Checklist: list.ID, Item: q.ID, Subject: subject}
			}
			put, value, note := placeAnswer(a, list.Form.Labels, at)
			if put != "" {
				if err := setText(f, sheet, put, value); err != nil {
					return nil, err
				}
			}
			if note != "" {
				if subject != "" {
					note = subject + ": " + note
				}
				notes = append(notes, note)
			}
			for role, v := range map[string]string{"where": a.Where, "bug": a.FindingID} {
				if c := cell(role); c != "" && v != "" {
					if err := setText(f, sheet, c, v); err != nil {
						return nil, err
					}
				}
			}
		}
		if len(notes) == 0 {
			continue
		}
		c := cell("note")
		if c == "" {
			c = cell("where")
		}
		if c == "" {
			warnings = append(warnings, FormWarning{Place: fmt.Sprintf("%s row %d", sheet, q.Row), Message: "the form has no column for: " + strings.Join(notes, "; ")})
			continue
		}
		old, err := f.GetCellValue(sheet, c)
		if err != nil {
			return nil, err
		}
		if old = strings.TrimSpace(old); old != "" {
			notes = append([]string{old}, notes...)
		}
		if err := setText(f, sheet, c, strings.Join(notes, "\n")); err != nil {
			return nil, err
		}
		if err := fitRow(f, sheet, q.Row, columnIndex(strings.TrimRight(c, "0123456789"))+1); err != nil {
			return nil, err
		}
	}
	return append(warnings, shortFormulas(sheet, g.formulas, list)...), nil
}

// addAnswerColumns gives a list of questions that has no place for an answer two columns
// after its last one.
func addAnswerColumns(f *excelize.File, g grid, list Checklist) (map[string]string, error) {
	columns := maps.Clone(list.Form.Columns)
	if columns == nil {
		columns = map[string]string{}
	}
	at := 0
	rows := []int{list.Form.HeaderRow}
	for _, q := range list.Items {
		rows = append(rows, q.Row)
	}
	for _, r := range rows {
		if r > 0 && r <= len(g.rows) {
			at = max(at, len(g.rows[r-1]))
		}
	}
	for _, c := range []struct {
		role, title string
		width       float64
	}{{"result", "Kết quả", 14}, {"note", "Ghi chú", 50}} {
		if columns[c.role] != "" {
			continue
		}
		col := columnName(at)
		columns[c.role] = col
		if err := f.SetColWidth(g.sheet, col, col, c.width); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r == 0 {
				continue
			}
			if at > 0 {
				style, err := f.GetCellStyle(g.sheet, cellName(at-1, r))
				if err != nil {
					return nil, err
				}
				if style == 0 { // a workbook without styles refuses even the default one
					continue
				}
				if err := f.SetCellStyle(g.sheet, cellName(at, r), cellName(at, r), style); err != nil {
					return nil, err
				}
			}
		}
		if h := list.Form.HeaderRow; h > 0 {
			if err := f.SetCellStr(g.sheet, col+strconv.Itoa(h), c.title); err != nil {
				return nil, err
			}
		}
		at++
	}
	return columns, nil
}

func isAnswerColumn(role string) bool {
	kind, _, _ := strings.Cut(role, "@")
	return slices.Contains([]string{"yes", "no", "na", "pending", "result"}, kind)
}

func columnSubjects(columns map[string]string) []string {
	seen := map[string]bool{}
	for role := range columns {
		if kind, subject, _ := strings.Cut(role, "@"); isAnswerColumn(kind) {
			seen[subject] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// placeAnswer says which cell gets what, and what the note has to explain. at returns the
// cell of a column role, or "" when the form has none.
func placeAnswer(a Answer, labels map[string]string, at func(role string) string) (cell, value, note string) {
	open := func() (string, string, string) {
		note := "Chưa xét"
		if a.Reason != "" {
			note += ": " + a.Reason
		}
		if c := at("pending"); c != "" {
			return c, "x", a.Reason
		}
		if c := at("result"); c != "" && labels[StatusNotAssessed] != "" {
			return c, labels[StatusNotAssessed], a.Reason
		}
		return "", "", note
	}
	tick := ""
	switch a.Status {
	case StatusPass, StatusInherited:
		tick = "yes"
		if a.Value == "no" { // a question that may be answered no
			tick = "no"
		}
		if a.By == "inherited" {
			note = "Kế thừa, ngày " + a.Since
		}
		if a.Value == "no" && a.Reason != "" {
			note = a.Reason
		}
	case StatusFail:
		tick, note = "no", strings.TrimPrefix(a.FindingID+": "+a.Reason, ": ")
		note = strings.TrimSuffix(note, ": ")
		if a.Value == "" {
			note = strings.TrimSuffix(notMentioned+" ("+a.FindingID+")", " ()")
		}
	case StatusNotApplicable:
		tick, note = "na", a.Reason
	default:
		return open()
	}
	if c := at(tick); c != "" {
		return c, "x", note
	}
	if c := at("result"); c != "" {
		status := a.Status
		if tick == "no" {
			status = StatusFail
			if a.Status == StatusPass {
				status = StatusPass
			}
		}
		return c, cmp.Or(labels[status], statusLabels[status]), note
	}
	if tick == "na" {
		return "", "", strings.TrimSuffix("N/A: "+a.Reason, ": ")
	}
	return "", "", strings.TrimSuffix(statusLabels[a.Status]+": "+note, ": ")
}

// shortFormulas names the totals that count only some of the questions of a part. A total
// of whole sections is what the form means.
func shortFormulas(sheet string, formulas map[string]string, list Checklist) []FormWarning {
	answers := map[string]bool{}
	for role, c := range list.Form.Columns {
		if isAnswerColumn(role) {
			answers[c] = true
		}
	}
	first, last := map[string]int{}, map[string]int{}
	top, bottom := 0, 0
	for _, q := range list.Items {
		if q.Row == 0 {
			continue
		}
		if first[q.Section] == 0 {
			first[q.Section] = q.Row
		}
		last[q.Section] = q.Row
		if top == 0 {
			top = q.Row
		}
		bottom = max(bottom, q.Row)
	}
	var out []FormWarning
	for _, cell := range slices.Sorted(maps.Keys(formulas)) {
		for _, m := range rangeRef.FindAllStringSubmatch(formulas[cell], -1) {
			col := strings.Trim(m[1], "$")
			from, _ := strconv.Atoi(m[2])
			to, _ := strconv.Atoi(m[4])
			if !answers[col] || col != strings.Trim(m[3], ":$") || to < top || from > bottom || from == to {
				continue
			}
			var left []string
			for _, q := range list.Items {
				a, b := first[q.Section], last[q.Section]
				inside := q.Row >= from && q.Row <= to
				if q.Row > 0 && !inside && a <= to && b >= from { // a part of its section is counted
					left = append(left, strconv.Itoa(q.Row))
				}
			}
			if len(left) > 0 {
				out = append(out, FormWarning{Place: sheet + "!" + cell, Message: fmt.Sprintf("the formula %s leaves out row %s", formulas[cell], strings.Join(left, ", "))})
			}
		}
	}
	return out
}

// buildChecklist makes a plain workbook, one sheet for each checklist.
func buildChecklist(lists []Checklist, answers []Answer, d FormData) ([]byte, error) {
	b := newBook()
	defer b.f.Close()
	for _, list := range lists {
		var mine []Answer
		subjects := false
		for _, a := range answers {
			if a.Checklist == list.ID {
				mine = append(mine, a)
				subjects = subjects || a.Subject != ""
			}
		}
		title, _ := d.field("run.title", nil)
		name := cmp.Or(list.Name, list.ID)
		b.sheet(name)
		b.title(name, textOr(title))
		head := []string{"Mã", "Câu hỏi", "Có", "Không", "N/A", "Chưa xét", "Vị trí", "Ghi chú"}
		widths := []float64{16, 60, 8, 8, 8, 10, 32, 50}
		if subjects {
			head, widths = append([]string{"Đối tượng"}, head...), append([]float64{20}, widths...)
		}
		b.header(head, widths)
		section := ""
		row := func(q ChecklistItem, a Answer) {
			if q.Section != section && q.Section != "" {
				section = q.Section
				b.band(section, len(head))
			}
			roles := []string{"yes", "no", "na", "pending"}
			put, value, note := placeAnswer(a, nil, func(role string) string {
				if slices.Contains(roles, role) {
					return role
				}
				return ""
			})
			cells := []any{q.ID, q.Text}
			for _, role := range roles {
				if role == put {
					cells = append(cells, value)
				} else {
					cells = append(cells, "")
				}
			}
			cells = append(cells, a.Where, note)
			if subjects {
				cells = append([]any{a.Subject}, cells...)
			}
			b.row(cells...)
		}
		if len(mine) == 0 {
			for _, q := range list.Items {
				row(q, Answer{})
			}
		}
		for _, a := range mine {
			if q, ok := list.Item(a.Item); ok {
				row(q, a)
			}
		}
	}
	return b.bytes()
}

func textOr(v any) string {
	if v == nil {
		return ""
	}
	return textOf(v)
}
