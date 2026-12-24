package sdlcaudit

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

var errNotExcel = errors.New("not a readable Excel file")

func openXLSX(raw []byte) (*excelize.File, error) {
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errNotExcel, err)
	}
	return f, nil
}

func saveXLSX(f *excelize.File) ([]byte, error) {
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// FillXLSX replaces the marks of a workbook. Styles, pictures and formulas stay.
func FillXLSX(tpl []byte, d FormData) ([]byte, []FormWarning, error) {
	f, err := openXLSX(tpl)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if err := fillMarks(f, d); err != nil {
		return nil, nil, err
	}
	out, err := saveXLSX(f)
	return out, nil, err
}

func fillMarks(f *excelize.File, d FormData) error {
	for _, sheet := range f.GetSheetList() {
		rows, err := f.GetRows(sheet)
		if err != nil {
			return err
		}
		// From the bottom up, so a repeated row does not move those still to come.
		for r := len(rows); r >= 1; r-- {
			list := ""
			for _, text := range rows[r-1] {
				if l, _, ok := repeatMark(text); ok {
					list = l
				}
			}
			if list != "" {
				if err := repeatRow(f, sheet, r, rows[r-1], list, d); err != nil {
					return err
				}
				continue
			}
			for c, text := range rows[r-1] {
				if strings.Contains(text, "{{") {
					if err := setMarked(f, sheet, cellName(c, r), text, d, nil); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func setMarked(f *excelize.File, sheet, cell, text string, d, row FormData) error {
	fail := func(err error) error { return fmt.Errorf("%s!%s: %w", sheet, cell, err) }
	if m := formMark.FindStringSubmatchIndex(text); m != nil && strings.TrimSpace(text) == text[m[0]:m[1]] {
		v, err := d.valueOf(text[m[2]:m[3]], row)
		if err != nil {
			return fail(err)
		}
		switch v.(type) { // a number stays a number, so the form's own formulas can use it
		case float64, int:
			return f.SetCellValue(sheet, cell, v)
		}
		return setText(f, sheet, cell, textOf(v))
	}
	v, err := d.render(text, row)
	if err != nil {
		return fail(err)
	}
	return setText(f, sheet, cell, v)
}

const maxCellText = 32000 // Excel refuses a cell above 32,767 characters

// setText always writes text, so nothing from a project becomes a formula.
func setText(f *excelize.File, sheet, cell, v string) error {
	if v = clip(cleanText(v), maxCellText); v == "" {
		return f.SetCellValue(sheet, cell, nil)
	}
	return f.SetCellStr(sheet, cell, v)
}

func repeatRow(f *excelize.File, sheet string, r int, texts []string, list string, d FormData) error {
	elements, err := d.elements(list)
	if err != nil {
		return fmt.Errorf("%s row %d: %w", sheet, r, err)
	}
	if len(elements) == 0 {
		first := true
		for c, text := range texts {
			if !strings.Contains(text, "{{") {
				continue
			}
			v := ""
			if first {
				v, first = emptyList, false
			}
			if err := setText(f, sheet, cellName(c, r), v); err != nil {
				return err
			}
		}
		return nil
	}
	n := len(elements)
	// The width counts styled cells without text too, or their borders would be missing.
	width := len(texts)
	if dim, err := f.GetSheetDimension(sheet); err == nil {
		if _, end, ok := strings.Cut(dim, ":"); ok {
			if c, _, err := excelize.CellNameToCoordinates(end); err == nil {
				width = max(width, min(c, 60))
			}
		}
	}
	styles, formulas := make([]int, width), make([]string, width)
	for c := range width {
		styles[c], _ = f.GetCellStyle(sheet, cellName(c, r))
		formulas[c], _ = f.GetCellFormula(sheet, cellName(c, r))
	}
	height, _ := f.GetRowHeight(sheet, r)
	merges, err := f.GetMergeCells(sheet)
	if err != nil {
		return err
	}
	var flat [][2]int
	for _, m := range merges {
		c1, r1, err1 := excelize.CellNameToCoordinates(m.GetStartAxis())
		c2, r2, err2 := excelize.CellNameToCoordinates(m.GetEndAxis())
		if err1 == nil && err2 == nil && r1 == r && r2 == r {
			flat = append(flat, [2]int{c1 - 1, c2 - 1})
		}
	}
	if n > 1 {
		if err := f.InsertRows(sheet, r+1, n-1); err != nil {
			return err
		}
		if err := stretchRanges(f, sheet, r, n-1); err != nil {
			return err
		}
	}
	for i, e := range elements {
		e = numbered(e, i)
		at := r + i
		if i > 0 {
			if height != plainRowHeight {
				if err := f.SetRowHeight(sheet, at, height); err != nil {
					return err
				}
			}
			for c, s := range styles {
				if s != 0 {
					if err := f.SetCellStyle(sheet, cellName(c, at), cellName(c, at), s); err != nil {
						return err
					}
				}
				if formulas[c] != "" {
					if err := f.SetCellFormula(sheet, cellName(c, at), moveRow(formulas[c], r, i)); err != nil {
						return err
					}
				}
			}
			for _, m := range flat {
				if err := f.MergeCell(sheet, cellName(m[0], at), cellName(m[1], at)); err != nil {
					return err
				}
			}
		}
		for c, text := range texts {
			if formulas[c] != "" {
				continue
			}
			if _, rest, ok := repeatMark(text); ok {
				text = rest
			}
			if !strings.Contains(text, "{{") {
				if text != "" || strings.Contains(texts[c], "{{") {
					if err := setText(f, sheet, cellName(c, at), text); err != nil {
						return err
					}
				}
				continue
			}
			if err := setMarked(f, sheet, cellName(c, at), text, d, e); err != nil {
				return err
			}
		}
		if err := fitRow(f, sheet, at, width); err != nil {
			return err
		}
	}
	return nil
}

const (
	plainRowHeight = 15.0
	maxRowHeight   = 400.0
)

// fitRow makes a row high enough for its wrapped text. Spreadsheet programs keep the
// height stored in the file, so a longer answer would be cut off.
func fitRow(f *excelize.File, sheet string, row, width int) error {
	have, err := f.GetRowHeight(sheet, row)
	if err != nil {
		return err
	}
	need := 0.0
	for c := range width {
		cell := cellName(c, row)
		text, err := f.GetCellValue(sheet, cell)
		if err != nil {
			return err
		}
		if len(text) < 8 && !strings.Contains(text, "\n") {
			continue
		}
		id, err := f.GetCellStyle(sheet, cell)
		if err != nil {
			return err
		}
		style, err := f.GetStyle(id)
		if err != nil || style.Alignment == nil || !style.Alignment.WrapText {
			continue
		}
		cols, err := f.GetColWidth(sheet, columnName(c))
		if err != nil {
			return err
		}
		size := 11.0
		if style.Font != nil && style.Font.Size > 0 {
			size = style.Font.Size
		}
		need = max(need, textHeight(text, cols*11/size, size))
	}
	if need = min(need, maxRowHeight); need > have {
		return f.SetRowHeight(sheet, row, need)
	}
	return nil
}

func textHeight(text string, columns, size float64) float64 {
	lines := 0
	for l := range strings.SplitSeq(text, "\n") {
		lines += 1 + int(float64(utf8.RuneCountInString(l))/max(columns*1.05, 1))
	}
	return float64(lines)*size*1.36 + 3
}

var (
	rangeRef = regexp.MustCompile(`(\$?[A-Z]{1,3}\$?)(\d+)(:\$?[A-Z]{1,3}\$?)(\d+)`)
	rowRef   = regexp.MustCompile(`(^|[^A-Za-z0-9_$!.])([A-Z]{1,3})(\d+)\b`)
)

// stretchRanges makes the sheet's formulas whose range ends on the repeated row cover the
// added rows as well.
func stretchRanges(f *excelize.File, sheet string, r, added int) error {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return err
	}
	for i, row := range rows {
		for c := range row {
			cell := cellName(c, i+1)
			fx, _ := f.GetCellFormula(sheet, cell)
			if fx == "" {
				continue
			}
			next := rangeRef.ReplaceAllStringFunc(fx, func(ref string) string {
				m := rangeRef.FindStringSubmatch(ref)
				from, _ := strconv.Atoi(m[2])
				to, _ := strconv.Atoi(m[4])
				if from <= r && to == r {
					to += added
				}
				return m[1] + m[2] + m[3] + strconv.Itoa(to)
			})
			if next != fx {
				if err := f.SetCellFormula(sheet, cell, next); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// moveRow points the references to row r in a copied formula at the copy's own row.
func moveRow(fx string, r, by int) string {
	return rowRef.ReplaceAllStringFunc(fx, func(ref string) string {
		m := rowRef.FindStringSubmatch(ref)
		if m[3] != strconv.Itoa(r) {
			return ref
		}
		return m[1] + m[2] + strconv.Itoa(r+by)
	})
}

// FormScan is what a form still holds: marks, answers of an earlier use and formulas.
type FormScan struct {
	Kind     string            `json:"kind"` // "xlsx" or "docx"
	Marks    []string          `json:"marks"`
	Stale    []string          `json:"stale,omitempty"`
	Formulas map[string]string `json:"formulas,omitempty"`
}

// ScanForm reads a form of either kind, told apart by its content.
func ScanForm(raw []byte) (FormScan, error) {
	s := FormScan{Marks: []string{}, Formulas: map[string]string{}}
	add := func(text string) {
		for _, m := range formMark.FindAllString(text, -1) {
			if !slices.Contains(s.Marks, m) {
				s.Marks = append(s.Marks, m)
			}
		}
	}
	if isDOCX(raw) {
		s.Kind = "docx"
		err := eachParagraph(raw, func(_, text string) { add(text) })
		return s, err
	}
	f, err := openXLSX(raw)
	if err != nil {
		return s, err
	}
	defer f.Close()
	s.Kind = "xlsx"
	for _, sheet := range f.GetSheetList() {
		g, err := readGrid(f, sheet)
		if err != nil {
			return s, err
		}
		for _, row := range g.rows {
			for _, text := range row {
				add(text)
			}
		}
		for cell, fx := range g.formulas {
			s.Formulas[sheet+"!"+cell] = fx
		}
		if row, columns, _ := g.findHeader(ImportOptions{}); row > 0 {
			_, rep := g.questions("x", row, columns)
			for _, cell := range rep.StaleAnswers {
				s.Stale = append(s.Stale, sheet+"!"+cell)
			}
		}
	}
	return s, nil
}
