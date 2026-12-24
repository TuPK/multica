package sdlcaudit

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// book writes the workbooks that have no form of the organisation. The first error stops
// it; bytes returns it.
type book struct {
	f      *excelize.File
	name   string
	line   int
	styles map[string]int
	widths []float64
	used   map[string]bool
	err    error
}

func newBook() *book {
	b := &book{f: excelize.NewFile(), styles: map[string]int{}, used: map[string]bool{}}
	var border []excelize.Border
	for _, side := range []string{"left", "right", "top", "bottom"} {
		border = append(border, excelize.Border{Type: side, Color: "BFC5CC", Style: 1})
	}
	font := func(size float64, bold bool, color string) *excelize.Font {
		return &excelize.Font{Family: "Times New Roman", Size: size, Bold: bold, Color: color}
	}
	fill := func(color string) excelize.Fill {
		return excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{color}}
	}
	for name, s := range map[string]*excelize.Style{
		"title": {Font: font(15, true, "1F2933")},
		"sub":   {Font: font(11, false, "52606D")},
		"head":  {Font: font(11, true, "FFFFFF"), Fill: fill("33475B"), Border: border, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}},
		"band":  {Font: font(11, true, "1F2933"), Fill: fill("E4E8ED"), Border: border, Alignment: &excelize.Alignment{Vertical: "center"}},
		"cell":  {Font: font(11, false, "1F2933"), Border: border, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}},
		"tick":  {Font: font(11, false, "1F2933"), Border: border, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "top"}},
	} {
		id, err := b.f.NewStyle(s)
		b.check(err)
		b.styles[name] = id
	}
	return b
}

func (b *book) check(err error) {
	if b.err == nil {
		b.err = err
	}
}

var sheetName = strings.NewReplacer(":", " ", "\\", " ", "/", " ", "?", " ", "*", " ", "[", "(", "]", ")", "'", " ")

// sheet starts a sheet. Excel allows 31 characters and no two equal names.
func (b *book) sheet(name string) {
	name = strings.TrimSpace(sheetName.Replace(name))
	short := func(s string, n int) string {
		if r := []rune(s); len(r) > n {
			return strings.TrimSpace(string(r[:n]))
		}
		return s
	}
	unique := short(name, 31)
	for i := 2; unique == "" || b.used[strings.ToLower(unique)]; i++ {
		unique = fmt.Sprintf("%s %d", short(name, 27), i)
	}
	if len(b.used) == 0 {
		b.check(b.f.SetSheetName("Sheet1", unique))
	} else {
		_, err := b.f.NewSheet(unique)
		b.check(err)
	}
	b.used[strings.ToLower(unique)] = true
	b.name, b.line = unique, 0
	landscape, a4, one, zero, yes := "landscape", 9, 1, 0, true
	b.check(b.f.SetPageLayout(unique, &excelize.PageLayoutOptions{Orientation: &landscape, Size: &a4, FitToWidth: &one, FitToHeight: &zero}))
	b.check(b.f.SetSheetProps(unique, &excelize.SheetPropsOptions{FitToPage: &yes}))
}

func (b *book) put(col int, style string, v any) {
	cell := cellName(col, b.line)
	switch v := v.(type) {
	case nil:
	case string:
		b.check(setText(b.f, b.name, cell, v))
	default:
		b.check(b.f.SetCellValue(b.name, cell, v))
	}
	b.check(b.f.SetCellStyle(b.name, cell, cell, b.styles[style]))
}

func (b *book) title(title, sub string) {
	b.line++
	b.put(0, "title", title)
	if sub != "" {
		b.line++
		b.put(0, "sub", sub)
	}
	b.line++
}

func (b *book) header(names []string, widths []float64) {
	b.line++
	b.widths = widths
	for i, n := range names {
		b.put(i, "head", n)
		b.check(b.f.SetColWidth(b.name, columnName(i), columnName(i), widths[i]))
	}
	b.check(b.f.SetPanes(b.name, &excelize.Panes{Freeze: true, YSplit: b.line, TopLeftCell: cellName(0, b.line+1), ActivePane: "bottomLeft"}))
	ref := fmt.Sprintf("'%s'!$%d:$%d", b.name, b.line, b.line)
	b.check(b.f.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Titles", RefersTo: ref, Scope: b.name}))
}

func (b *book) band(text string, width int) {
	b.line++
	for i := range width {
		b.put(i, "band", nil)
	}
	b.put(0, "band", text)
	b.check(b.f.MergeCell(b.name, cellName(0, b.line), cellName(width-1, b.line)))
}

func (b *book) row(cells ...any) {
	b.line++
	lines := 1
	for i, v := range cells {
		style := "cell"
		if v == "x" {
			style = "tick"
		}
		b.put(i, style, v)
		if s, ok := v.(string); ok && i < len(b.widths) {
			n := 0
			for l := range strings.SplitSeq(s, "\n") {
				n += 1 + int(float64(utf8.RuneCountInString(l))/(b.widths[i]*1.05))
			}
			lines = max(lines, n)
		}
	}
	// Excel fits the height of a wrapped row only when a person edits it.
	b.check(b.f.SetRowHeight(b.name, b.line, min(float64(lines)*15+3, 400)))
}

func (b *book) bytes() ([]byte, error) {
	if b.err != nil {
		return nil, b.err
	}
	return saveXLSX(b.f)
}
