package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/unicode/norm"
)

var (
	// sampleText is text a form asks to be replaced: <name>, [name], dots or underscores.
	sampleText     = regexp.MustCompile(`<[^<>{}\n]{2,120}>|\[[^\[\]{}\n]*\p{L}{2}[^\[\]{}\n]*\]|\.{4,}|…+(?:[.…\s]*…)*|_{3,}`)
	signatureLabel = regexp.MustCompile(`^(chữ ký|ký tên|ký và ghi rõ họ tên|ký ghi rõ họ tên|ký|người (phê duyệt|duyệt|ký|lập|kiểm tra)|đại diện .*|signature|signed by|approved by|reviewed by|prepared by)$`)
)

const (
	maxLabel       = 300
	maxQuestion    = 4000
	maxHeaderTitle = 80
)

func label(s string) string {
	return clip(strings.Join(strings.Fields(norm.NFC.String(s)), " "), maxLabel)
}

// scanXLSX reads every visible sheet: the questions and answer columns of a checklist, the
// columns of any other table, the labels that end with a colon and the totals.
func scanXLSX(raw []byte) ([]Slot, error) {
	f, err := openXLSX(raw)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []Slot{}
	for _, sheet := range f.GetSheetList() {
		if visible, err := f.GetSheetVisible(sheet); err != nil || !visible {
			continue
		}
		g, err := readGrid(f, sheet)
		if err != nil {
			return nil, err
		}
		s := sheetScan{f: f, g: g, options: listOptions(f, sheet), merges: mergedCells(f, sheet)}
		s.scan()
		out = append(out, s.out...)
	}
	return out, nil
}

type sheetScan struct {
	f       *excelize.File
	g       grid
	options []cellOptions
	merges  map[string]string // cell -> last cell of the merged range it starts
	out     []Slot
}

type cellOptions struct {
	ranges [][4]int // first and last column and row
	values []string
}

// listOptions reads the choices a sheet offers in its cells.
func listOptions(f *excelize.File, sheet string) []cellOptions {
	var out []cellOptions
	list, _ := f.GetDataValidations(sheet)
	for _, v := range list {
		if v.Type != "list" {
			continue
		}
		var o cellOptions
		if inner, ok := strings.CutPrefix(strings.TrimSpace(v.Formula1), `"`); ok {
			for value := range strings.SplitSeq(strings.TrimSuffix(inner, `"`), ",") {
				if value = strings.TrimSpace(value); value != "" {
					o.values = append(o.values, value)
				}
			}
		} else {
			o.values = rangeValues(f, sheet, v.Formula1)
		}
		for part := range strings.FieldsSeq(v.Sqref) {
			from, to, ok := strings.Cut(part, ":")
			if !ok {
				to = from
			}
			c1, r1, err1 := excelize.CellNameToCoordinates(from)
			c2, r2, err2 := excelize.CellNameToCoordinates(to)
			if err1 == nil && err2 == nil {
				o.ranges = append(o.ranges, [4]int{c1 - 1, r1, c2 - 1, r2})
			}
		}
		if len(o.values) > 0 && len(o.values) <= 30 {
			out = append(out, o)
		}
	}
	return out
}

func rangeValues(f *excelize.File, sheet, ref string) []string {
	ref = strings.ReplaceAll(strings.TrimPrefix(ref, "="), "$", "")
	if s, cells, ok := strings.Cut(ref, "!"); ok {
		sheet, ref = strings.Trim(s, "'"), cells
	}
	from, to, ok := strings.Cut(ref, ":")
	if !ok {
		return nil
	}
	c1, r1, err1 := excelize.CellNameToCoordinates(from)
	c2, r2, err2 := excelize.CellNameToCoordinates(to)
	if err1 != nil || err2 != nil || (c2-c1+1)*(r2-r1+1) > 30 {
		return nil
	}
	var out []string
	for r := r1; r <= r2; r++ {
		for c := c1; c <= c2; c++ {
			if v, _ := f.GetCellValue(sheet, cellName(c-1, r)); strings.TrimSpace(v) != "" {
				out = append(out, strings.TrimSpace(v))
			}
		}
	}
	return out
}

func (s *sheetScan) choices(col, row int) []string {
	for _, o := range s.options {
		for _, r := range o.ranges {
			if col >= r[0] && col <= r[2] && row >= r[1] && row <= r[3] {
				return o.values
			}
		}
	}
	return nil
}

func mergedCells(f *excelize.File, sheet string) map[string]string {
	out := map[string]string{}
	list, _ := f.GetMergeCells(sheet)
	for _, m := range list {
		out[m.GetStartAxis()] = m.GetEndAxis()
	}
	return out
}

// after returns the column right of a cell, or of the merged range it starts.
func (s *sheetScan) after(col, row int) int {
	if end := s.merges[cellName(col, row)]; end != "" {
		if c, _, err := excelize.CellNameToCoordinates(end); err == nil {
			return c
		}
	}
	return col + 1
}

func (s *sheetScan) place(col, row int) string { return s.g.sheet + "!" + cellName(col, row) }

func (s *sheetScan) add(x Slot) { s.out = append(s.out, x) }

func (s *sheetScan) scan() {
	g := s.g
	title := ""
	for r := 1; r <= min(len(g.rows), 8) && title == ""; r++ {
		for c := range g.rows[r-1] {
			if t := g.at(c, r); len([]rune(t)) > 3 && !strings.HasSuffix(t, ":") {
				title = label(t)
				break
			}
		}
	}
	row, columns := g.checklistHeader()
	var list Checklist
	if row > 0 {
		list, _ = g.questions("q", row, columns)
	}
	if len(list.Items) == 0 {
		s.free(1, len(g.rows), title)
		return
	}
	s.free(1, row-1, title)
	table := s.table(row, title)
	asked := map[int]bool{}
	last := row
	for _, q := range list.Items {
		asked[q.Row] = true
		last = max(last, q.Row)
	}
	for c := range g.rows[row-1] {
		t := g.at(c, row)
		if t == "" {
			continue
		}
		slot := Slot{Kind: "column", Label: label(t), Context: title, Table: table, Place: s.place(c, row)}
		if len(list.Items) > 0 {
			slot.Options = s.choices(c, list.Items[0].Row)
		}
		role := headerRole(t)
		if role != "question" && role != "number" && role != "hint" && role != "required" {
			for _, q := range list.Items {
				if fx := g.formulas[cellName(c, q.Row)]; fx != "" {
					slot.Value = "=" + fx
				} else if g.at(c, q.Row) != "" {
					slot.Prefilled = true
				}
			}
		}
		s.add(slot)
	}
	question := columnIndex(columns["question"])
	for _, q := range list.Items {
		ask := q
		ask.ID, ask.Row, ask.Section, ask.Text = "", 0, "", ""
		s.add(Slot{Kind: "question", Label: clip(strings.Join(strings.Fields(norm.NFC.String(q.Text)), " "), maxQuestion), Context: label(q.Section), Table: table, Place: s.place(question, q.Row), Ask: &ask})
	}
	s.totals(row+1, len(g.rows), asked, row, table)
	s.free(last+1, len(g.rows), title)
}

// checklistHeader finds the header of a sheet of questions. A list without any place for an
// answer counts, and a table that only counts results does not.
func (g grid) checklistHeader() (int, map[string]string) {
	row, columns, _ := g.findHeader(ImportOptions{})
	if row > 0 {
		c := columnIndex(columns["question"])
		if headerRole(g.at(c, row)) == "question" || g.averageText(c, row) >= 25 {
			return row, columns
		}
		return 0, nil
	}
	for r := 1; r <= min(len(g.rows), headerRows); r++ {
		for c := range g.rows[r-1] {
			if headerRole(g.at(c, r)) != "question" || g.averageText(c, r) < 25 {
				continue
			}
			columns := map[string]string{"question": columnName(c)}
			for i := range g.rows[r-1] {
				if role := headerRole(g.at(i, r)); role == "number" || role == "required" || role == "hint" || role == "note" {
					columns[role] = columnName(i)
				}
			}
			return r, columns
		}
	}
	return 0, nil
}

func (g grid) averageText(col, header int) int {
	total, n := 0, 0
	for r := header + 1; r <= min(len(g.rows), header+30); r++ {
		if t := g.at(col, r); t != "" {
			total, n = total+len([]rune(t)), n+1
		}
	}
	return total / max(n, 1)
}

func (s *sheetScan) table(row int, context string) string {
	id := s.place(0, row)
	var titles []string
	for c := range s.g.rows[row-1] {
		if t := s.g.at(c, row); t != "" {
			titles = append(titles, label(t))
		}
	}
	s.add(Slot{ID: id, Kind: "table", Label: clip(strings.Join(titles, " | "), maxLabel), Context: context, Place: id})
	return id
}

// totals adds the formulas beside the questions, which count the answers.
func (s *sheetScan) totals(from, to int, asked map[int]bool, header int, table string) {
	for r := from; r <= to; r++ {
		if asked[r] {
			continue
		}
		for c := range s.g.rows[r-1] {
			if s.g.formulas[cellName(c, r)] == "" {
				continue
			}
			name := ""
			for i := range c {
				if t := s.g.at(i, r); t != "" && !isNumber(t) {
					name = t
					break
				}
			}
			s.add(Slot{Kind: "formula", Label: label(name), Context: label(s.g.at(c, header)), Table: table, Place: s.place(c, r), Value: s.g.formulas[cellName(c, r)]})
		}
	}
}

// headerRow reports whether a row names the columns of a table.
func (g grid) headerRow(r int) bool {
	names, known := 0, 0
	counts := map[string]bool{}
	for c := range g.rows[r-1] {
		t := g.at(c, r)
		if t == "" {
			continue
		}
		if len([]rune(t)) > maxHeaderTitle || isNumber(t) || strings.HasSuffix(t, ":") || g.formulas[cellName(c, r)] != "" {
			return false
		}
		names++
		switch role := headerRole(t); role {
		case "":
		case "yes", "no", "na", "pending": // "Pass" is also what a row of results says
			counts[role] = true
		default:
			known++
		}
	}
	return names >= 3 && (known > 0 || len(counts) > 1)
}

// free reads the rows outside a checklist: tables, labels with a value beside them, and
// sample text.
func (s *sheetScan) free(from, to int, title string) {
	g := s.g
	for r := from; r <= to; r++ {
		if g.headerRow(r) {
			r = s.plainTable(r, to, title)
			continue
		}
		for c := range g.rows[r-1] {
			t := g.at(c, r)
			switch {
			case t == "" || strings.Contains(t, "{{") || g.formulas[cellName(c, r)] != "":
			case strings.HasSuffix(t, ":"):
				at := s.after(c, r)
				value := g.at(at, r)
				if strings.HasSuffix(value, ":") {
					continue
				}
				if fx := g.formulas[cellName(at, r)]; fx != "" {
					s.add(Slot{Kind: "formula", Label: label(t), Context: title, Place: s.place(at, r), Value: fx})
					continue
				}
				s.addLabel(Slot{Kind: "label", Label: label(t), Context: title, Place: s.place(at, r), Value: label(value), Prefilled: value != "" && !sampleText.MatchString(value), Options: s.choices(at, r)})
			case sampleText.MatchString(t) && !g.labelled(c, r):
				s.add(Slot{Kind: "placeholder", Label: label(t), Context: title, Place: s.place(c, r), Value: label(t)})
			}
		}
	}
}

func (g grid) labelled(col, row int) bool {
	for c := col - 1; c >= 0; c-- {
		if t := g.at(c, row); t != "" {
			return strings.HasSuffix(t, ":")
		}
	}
	return false
}

func (s *sheetScan) addLabel(x Slot) {
	if signatureLabel.MatchString(normalize(x.Label)) {
		x.Kind = "signature"
	}
	s.add(x)
}

// plainTable adds the columns of a table that is not a checklist and returns its last row.
func (s *sheetScan) plainTable(header, to int, title string) int {
	g := s.g
	table := s.table(header, title)
	first := s.firstRow(header)
	last := g.tableEnd(first-1, to)
	for c := range g.rows[header-1] {
		t := g.at(c, header)
		if t == "" {
			continue
		}
		slot := Slot{Kind: "column", Label: label(t), Context: title, Table: table, Place: s.place(c, header)}
		if last >= first {
			slot.Options = s.choices(c, first)
			slot.Value = label(g.at(c, first))
			slot.Prefilled = slot.Value != ""
		}
		s.add(slot)
	}
	s.totals(last+1, min(last+1, to), nil, header, table)
	return max(last, first-1)
}

// firstRow returns the row below a header, which may be more than one row high.
func (s *sheetScan) firstRow(header int) int {
	last := header
	for c := range s.g.rows[header-1] {
		if end := s.merges[cellName(c, header)]; end != "" {
			if _, r, err := excelize.CellNameToCoordinates(end); err == nil {
				last = max(last, r)
			}
		}
	}
	return last + 1
}

// tableEnd returns the last row before an empty row, a total or the next header.
func (g grid) tableEnd(header, to int) int {
	for r := header + 1; r <= to; r++ {
		empty, first := true, ""
		for c := range g.rows[r-1] {
			if t := g.at(c, r); t != "" {
				if first == "" {
					first = t
				}
				empty = false
			}
		}
		if empty || summaryRow.MatchString(normalize(first)) || g.headerRow(r) {
			return r - 1
		}
	}
	return to
}

// Word -----------------------------------------------------------------------------------

// wordCell is one cell of a Word table with the grid column it starts at.
type wordCell struct {
	node     *xmlNode
	text     string
	col      int
	covered  bool // continues the cell above it
	restarts bool // is the top of a cell over several rows
}

type wordRow struct {
	node  *xmlNode
	cells []wordCell
}

func (r wordRow) at(col int) (wordCell, bool) {
	for i, c := range r.cells {
		if c.col == col || c.col < col && (i+1 == len(r.cells) || r.cells[i+1].col > col) {
			return c, true
		}
	}
	return wordCell{}, false
}

// below lists the nearest descendants with a name, not those inside another table.
func (n *xmlNode) below(name string) []*xmlNode {
	var out []*xmlNode
	for _, k := range n.kids {
		switch k.name {
		case name:
			out = append(out, k)
		case "tbl", "p":
		default:
			out = append(out, k.below(name)...)
		}
	}
	return out
}

var xmlVal = regexp.MustCompile(`\bval="([^"]*)"`)

// property returns the val of an element such as tcPr/gridSpan; ok tells whether it is there.
func (n *xmlNode) property(names ...string) (val string, ok bool) {
	for _, name := range names {
		i := slices.IndexFunc(n.kids, func(k *xmlNode) bool { return k.name == name })
		if i < 0 {
			return "", false
		}
		n = n.kids[i]
	}
	if m := xmlVal.FindSubmatch(n.open); m != nil {
		val = string(m[1])
	}
	return val, true
}

func (n *xmlNode) allText() string {
	var lines []string
	n.walk(func(x *xmlNode) bool {
		if x.name == "p" {
			if t := strings.TrimSpace(x.paragraphText()); t != "" {
				lines = append(lines, t)
			}
		}
		return true
	})
	return strings.Join(lines, "\n")
}

func (n *xmlNode) wordRows() []wordRow {
	var out []wordRow
	for _, tr := range n.below("tr") {
		row := wordRow{node: tr}
		col := 0
		for _, tc := range tr.below("tc") {
			span := 1
			if v, ok := tc.property("tcPr", "gridSpan"); ok {
				if s, err := strconv.Atoi(v); err == nil && s > 0 {
					span = s
				}
			}
			merge, merged := tc.property("tcPr", "vMerge")
			row.cells = append(row.cells, wordCell{node: tc, text: tc.allText(), col: col, covered: merged && merge != "restart", restarts: merged && merge == "restart"})
			col += span
		}
		out = append(out, row)
	}
	return out
}

// wordHeader returns how many rows name the columns: 0 for a table of labels and values.
func wordHeader(rows []wordRow) int {
	if len(rows) < 2 {
		return 0
	}
	known := 0
	two := len(rows[0].cells) == 2 // in such a table the first row may as well be a label and its value
	for _, c := range rows[0].cells {
		if c.text == "" || sampleText.MatchString(c.text) || len([]rune(c.text)) > maxHeaderTitle || strings.HasSuffix(c.text, ":") || isNumber(c.text) {
			return 0
		}
		if headerRole(c.text) != "" || !two && labelWords[normalize(c.text)] != "" {
			known++
		}
	}
	if len(rows[0].cells) < 2 || two && known == 0 {
		return 0
	}
	if len(rows) > 2 && slices.ContainsFunc(rows[0].cells, func(c wordCell) bool { return c.restarts }) && slices.ContainsFunc(rows[1].cells, func(c wordCell) bool { return c.covered }) {
		return 2
	}
	return 1
}

func wordTitles(rows []wordRow, header int) map[int]string {
	out := map[int]string{}
	width := 0
	for _, r := range rows[:header] {
		if n := len(r.cells); n > 0 {
			width = max(width, r.cells[n-1].col+1)
		}
	}
	for col := range width {
		title := ""
		for _, r := range rows[:header] {
			if c, ok := r.at(col); ok && !c.covered && c.text != "" && !strings.HasSuffix(title, label(c.text)) {
				title = strings.TrimSpace(title + " " + label(c.text))
			}
		}
		out[col] = title
	}
	return out
}

type wordScan struct {
	part       string
	paragraphs map[*xmlNode]int
	tables     map[*xmlNode]int
	levels     map[string]int
	context    string
	out        []Slot
}

// scanDOCX reads the body, headers and footers of a Word file in document order.
func scanDOCX(raw []byte) ([]Slot, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || !isDOCX(raw) {
		return nil, errNotWord
	}
	levels := map[string]int{}
	if styles, ok := zipPart(zr, "word/styles.xml"); ok {
		levels = wordHeadingLevels(styles)
	}
	out := []Slot{}
	for _, f := range zr.File {
		if !wordTextPart.MatchString(f.Name) {
			continue
		}
		body, ok := zipPart(zr, f.Name)
		if !ok {
			return nil, errNotWord
		}
		root, err := parseXML(body)
		if err != nil {
			return nil, err
		}
		s := wordScan{part: strings.TrimSuffix(strings.TrimPrefix(f.Name, "word/"), ".xml"), levels: levels}
		s.paragraphs, s.tables = numberNodes(root)
		if s.part != "document" {
			s.context = strings.TrimRight(s.part, "0123456789")
		}
		s.scan(root)
		out = append(out, s.out...)
	}
	return out, nil
}

// numberNodes numbers the paragraphs and tables of a part, which is how a place names them.
func numberNodes(root *xmlNode) (paragraphs, tables map[*xmlNode]int) {
	paragraphs, tables = map[*xmlNode]int{}, map[*xmlNode]int{}
	root.walk(func(n *xmlNode) bool {
		switch n.name {
		case "p":
			paragraphs[n] = len(paragraphs) + 1
		case "tbl":
			tables[n] = len(tables) + 1
		}
		return true
	})
	return paragraphs, tables
}

func (s *wordScan) scan(n *xmlNode) {
	for _, k := range n.kids {
		switch k.name {
		case "p":
			s.paragraph(k)
			for _, x := range k.kids {
				s.scan(x) // text boxes
			}
		case "tbl":
			s.table(k)
		case "sdt":
			s.control(k)
		default:
			s.scan(k)
		}
	}
}

func (s *wordScan) paragraph(p *xmlNode) {
	text := p.paragraphText()
	if strings.TrimSpace(text) == "" {
		return
	}
	n := s.paragraphs[p]
	spans := sampleText.FindAllStringIndex(text, -1)
	last := 0
	for _, m := range spans {
		before := strings.TrimSpace(text[last:m[0]])
		last = m[1]
		sample := text[m[0]:m[1]]
		name := before
		if sample[0] == '<' || sample[0] == '[' {
			name = strings.TrimSpace(before + " " + sample)
		}
		if name == "" {
			continue
		}
		s.add(Slot{Kind: "placeholder", Label: tail(label(name)), Context: s.context, Place: fmt.Sprintf("%s#p%d@%d-%d", s.part, n, m[0], m[1]), Value: label(sample)})
	}
	trimmed := strings.TrimSpace(text)
	if len(spans) == 0 && strings.HasSuffix(trimmed, ":") && len([]rune(trimmed)) <= maxHeaderTitle {
		s.add(Slot{Kind: "label", Label: label(trimmed), Context: s.context, Place: fmt.Sprintf("%s#p%d@%d-%d", s.part, n, len(text), len(text))})
	}
	style, _ := p.property("pPr", "pStyle")
	if s.part == "document" && (s.levels[style] > 0 || wordHeadingID.MatchString(style) || len([]rune(trimmed)) <= maxHeaderTitle && !strings.HasSuffix(trimmed, ".") && !strings.HasSuffix(trimmed, ":") && len(spans) == 0) {
		s.context = label(trimmed)
	}
}

// tail keeps the end of a long label, which is the part beside the place to fill.
func tail(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[len(r)-120:])
	}
	return s
}

func (s *wordScan) add(x Slot) {
	if x.Kind != "table" && x.Kind != "column" && signatureLabel.MatchString(normalize(x.Label)) {
		x.Kind = "signature"
	}
	s.out = append(s.out, x)
}

var controlName = regexp.MustCompile(`<(?:[\w.-]+:)?(?:alias|tag)\b[^>]*\bval="([^"]+)"`)

// control reads a content control that still shows its prompt. Any other one is plain text.
func (s *wordScan) control(n *xmlNode) {
	prompt := false
	name := ""
	for _, k := range n.kids {
		if k.name != "sdtPr" {
			continue
		}
		var b bytes.Buffer
		k.write(&b)
		if m := controlName.FindSubmatch(b.Bytes()); m != nil {
			name = string(m[1])
		}
		prompt = slices.ContainsFunc(k.kids, func(p *xmlNode) bool { return p.name == "showingPlcHdr" })
	}
	var first *xmlNode
	n.walk(func(x *xmlNode) bool {
		if x.name == "p" && first == nil {
			first = x
		}
		return first == nil
	})
	if !prompt || first == nil {
		s.scan(n)
		return
	}
	text := first.paragraphText()
	if name == "" {
		name = text
	}
	s.add(Slot{Kind: "placeholder", Label: label(name), Context: s.context, Place: fmt.Sprintf("%s#p%d@0-%d", s.part, s.paragraphs[first], len(text)), Value: label(text)})
}

func (s *wordScan) table(n *xmlNode) {
	rows := n.wordRows()
	at := fmt.Sprintf("%s#t%d", s.part, s.tables[n])
	context := s.context
	cell := func(r int, c wordCell) string { return fmt.Sprintf("%sr%dc%d", at, r+1, c.col+1) }
	inner := func(c wordCell) { // a nested table or sample text inside a cell that stays
		save := s.context
		for _, k := range c.node.kids {
			s.scan(&xmlNode{kids: []*xmlNode{k}})
		}
		s.context = save
	}
	if names, ok := signatureTable(rows); ok {
		s.out = append(s.out, Slot{Kind: "signature", Label: names, Context: context, Place: at})
		return
	}
	header := wordHeader(rows)
	if header == 0 {
		s.labelTable(rows, context, cell, inner)
		return
	}
	titles := wordTitles(rows, header)
	var names []string
	for _, col := range sortedInts(titles) {
		if titles[col] != "" {
			names = append(names, titles[col])
		}
	}
	s.add(Slot{ID: at, Kind: "table", Label: clip(strings.Join(names, " | "), maxLabel), Context: context, Place: at})
	for _, col := range sortedInts(titles) {
		if titles[col] == "" {
			continue
		}
		slot := Slot{Kind: "column", Label: titles[col], Context: context, Table: at, Place: fmt.Sprintf("%sc%d", at, col+1)}
		if len(rows) > header {
			if c, ok := rows[header].at(col); ok && c.col == col {
				slot.Value, slot.Prefilled = label(c.text), c.text != "" && !sampleText.MatchString(c.text)
			}
		}
		s.add(slot)
	}
	section := ""
	for r := header; r < len(rows); r++ {
		row := rows[r]
		if len(row.cells) == 1 && row.cells[0].text != "" { // a band over the whole width
			section = label(row.cells[0].text)
			continue
		}
		name, from := "", 0
		for i, c := range row.cells {
			if c.text != "" && !isNumber(c.text) && !romanNumber.MatchString(c.text) && !sampleText.MatchString(c.text) {
				name, from = label(c.text), i+1
				break
			}
		}
		if name == "" {
			continue // a row to repeat, not one with a meaning of its own
		}
		for _, c := range row.cells[from:] {
			title := titles[c.col]
			if c.covered || title == "" {
				continue
			}
			s.add(Slot{Kind: "cell", Label: name, Context: joinContext(title, section, context), Table: at, Place: cell(r, c), Value: label(c.text), Prefilled: c.text != "" && !sampleText.MatchString(c.text)})
		}
	}
}

func joinContext(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " / ")
}

var signHere = regexp.MustCompile(`(?i)\(\s*(đã )?ký\b|ký[, ]+(và )?ghi rõ họ|ký tên|\bsignature\b`)

// signatureTable recognises the block at the end of a paper where people sign.
func signatureTable(rows []wordRow) (string, bool) {
	var names []string
	found := false
	for i, r := range rows {
		for _, c := range r.cells {
			if i == 0 && c.text != "" {
				names = append(names, label(c.text))
			}
			found = found || signHere.MatchString(norm.NFC.String(c.text))
		}
	}
	return clip(strings.Join(names, " | "), maxLabel), found && len(rows) <= 6
}

// labelTable reads a table of labels with their values to the right.
func (s *wordScan) labelTable(rows []wordRow, context string, cell func(int, wordCell) string, inner func(wordCell)) {
	for r, row := range rows {
		for i := 0; i < len(row.cells); i++ {
			c := row.cells[i]
			if c.text == "" || c.covered {
				continue
			}
			if i+1 < len(row.cells) && len([]rune(c.text)) <= maxHeaderTitle && !sampleText.MatchString(c.text) && !isNumber(c.text) {
				v := row.cells[i+1]
				if !v.covered && !strings.HasSuffix(strings.TrimSpace(v.text), ":") {
					s.add(Slot{Kind: "cell", Label: label(c.text), Context: context, Place: cell(r, v), Value: label(v.text), Prefilled: v.text != "" && !sampleText.MatchString(v.text)})
					i++
					continue
				}
			}
			inner(c)
		}
	}
}

func sortedInts(m map[int]string) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
