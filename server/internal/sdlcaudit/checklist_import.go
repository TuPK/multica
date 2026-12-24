package sdlcaudit

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/unicode/norm"
)

type ImportOptions struct {
	ID, Sheet string
	Columns   map[string]string // role -> column letter; empty: found from the headers
	HeaderRow int
}

type ImportReport struct {
	Columns      map[string]string `json:"columns"`
	Items        int               `json:"items"`
	Sections     int               `json:"sections"`
	Skipped      []SkippedRow      `json:"skipped,omitempty"`
	StaleAnswers []string          `json:"stale_answers,omitempty"`
	Formulas     map[string]string `json:"formulas,omitempty"`
}

type SkippedRow struct {
	Row    int    `json:"row"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// headerWords maps a normalised column title to its role. A title that is not here is
// left to the agent that binds the form.
var headerWords = map[string]string{}

func init() {
	for role, words := range map[string]string{
		"question": "câu hỏi|nội dung|tiêu chí|tiêu chi|tên tiêu chí|tên tiêu chuẩn|nội dung kiểm tra|nội dung đánh giá|hạng mục|hạng mục kiểm tra|yêu cầu|question|criterion|criteria|item|check|description of check",
		"yes":      "yes|có|đạt|pass|passed|đáp ứng",
		"no":       "no|không|không đạt|fail|failed|không đáp ứng",
		"na":       "n a|na|không áp dụng|not applicable",
		"pending":  "chưa xét|chưa đánh giá|not reviewed|pending",
		"result":   "kết quả|trả lời|kết quả đánh giá|đánh giá|trạng thái|result|status|answer",
		"note":     "ghi chú|nhận xét|giải thích|note|notes|comment|comments|remark|remarks",
		"where":    "vị trí|dẫn chứng|tham chiếu|vị trí trong tài liệu|where|reference|evidence",
		"bug":      "bug|mã lỗi|lỗi|link bug",
		"hint":     "mô tả|hướng dẫn|diễn giải|mô tả chi tiết|guidance|description",
		"number":   "stt|tt|no#|mã|id|số tt",
		"required": "mức độ|điểm|bắt buộc|mức độ bắt buộc|required|level",
	} {
		for w := range strings.SplitSeq(words, "|") {
			headerWords[w] = role
		}
	}
}

// normalize folds text for comparison: NFC, lower case, no (*) marks, punctuation as one space.
func normalize(s string) string {
	s = strings.ToLower(norm.NFC.String(strings.ReplaceAll(s, "(*)", " ")))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && !strings.ContainsRune("<>%≥≤", r)
	}), " ")
}

func headerRole(title string) string {
	n := normalize(title)
	if n == "no" && strings.Contains(title, ".") { // "No." is a number column, "No" an answer
		return "number"
	}
	return headerWords[n]
}

var (
	summaryRow     = regexp.MustCompile(`^(tổng kết|tổng cộng|kết luận|tổng số|số mục|total|summary|conclusion)`)
	bulletRow      = regexp.MustCompile(`^\s*[-+•*–]\s*\S`) // a part of the question above it
	romanNumber    = regexp.MustCompile(`^[IVXLC]+[.)]?$`)
	addMoreRow     = regexp.MustCompile(`^<\s*(add|thêm)`)
	conditionalRow = regexp.MustCompile(`nếu (?:mục|câu|ý|tiêu chí)?.{0,60}(?:trả lời|là) .{0,5}có|if .{0,60} (?:is|answered) yes`)
	mentionedCell  = regexp.MustCompile(`có thể là có hoặc không|có hoặc không|yes or no`)
	optionalCell   = regexp.MustCompile(`khuyến nghị|không bắt buộc|tùy chọn|optional|recommended`)
)

// ImportChecklistXLSX reads the questions of a checklist workbook with the row each one is on.
func ImportChecklistXLSX(file string, o ImportOptions) (Checklist, ImportReport, error) {
	f, err := excelize.OpenFile(file)
	if err != nil {
		return Checklist{}, ImportReport{}, fmt.Errorf("%s cannot be read as a workbook: %w", file, err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if o.Sheet != "" {
		sheets = []string{o.Sheet}
	}
	var titles []string
	for _, sheet := range sheets {
		if visible, err := f.GetSheetVisible(sheet); err != nil || !visible {
			continue
		}
		g, err := readGrid(f, sheet)
		if err != nil {
			return Checklist{}, ImportReport{}, err
		}
		row, columns, seen := g.findHeader(o)
		titles = append(titles, seen...)
		if row == 0 {
			continue
		}
		list, report := g.questions(o.ID, row, columns)
		return list, report, nil
	}
	return Checklist{}, ImportReport{}, fmt.Errorf("no question column and answer column found; the headers seen are: %s", strings.Join(titles, ", "))
}

// grid is one sheet with the value of a merged range in its first cell only.
type grid struct {
	sheet    string
	rows     [][]string
	formulas map[string]string
	merged   map[int][2]int // row -> first and last column of the widest merged range on it
}

func readGrid(f *excelize.File, sheet string) (grid, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return grid{}, err
	}
	g := grid{sheet: sheet, rows: rows, formulas: map[string]string{}, merged: map[int][2]int{}}
	ranges, err := f.GetMergeCells(sheet)
	if err != nil {
		return grid{}, err
	}
	for _, m := range ranges {
		c1, r1, err1 := excelize.CellNameToCoordinates(m.GetStartAxis())
		c2, r2, err2 := excelize.CellNameToCoordinates(m.GetEndAxis())
		if err1 != nil || err2 != nil || r1 != r2 {
			continue
		}
		if old := g.merged[r1]; c2-c1 > old[1]-old[0] {
			g.merged[r1] = [2]int{c1 - 1, c2 - 1}
		}
	}
	for r, row := range rows {
		for c := range row {
			ref := cellName(c, r+1)
			if fx, _ := f.GetCellFormula(sheet, ref); fx != "" {
				g.formulas[ref] = fx
			}
		}
	}
	return g, nil
}

func cellName(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col+1, row)
	return name
}

func columnName(col int) string {
	name, _ := excelize.ColumnNumberToName(col + 1)
	return name
}

func columnIndex(name string) int {
	n, err := excelize.ColumnNameToNumber(name)
	if err != nil {
		return -1
	}
	return n - 1
}

func (g grid) at(col, row int) string {
	if row < 1 || row > len(g.rows) || col < 0 || col >= len(g.rows[row-1]) {
		return ""
	}
	return strings.TrimSpace(g.rows[row-1][col])
}

const headerRows = 25

func (g grid) findHeader(o ImportOptions) (row int, columns map[string]string, seen []string) {
	if len(o.Columns) > 0 && o.HeaderRow > 0 {
		return o.HeaderRow, o.Columns, nil
	}
	for r := 1; r <= min(len(g.rows), headerRows); r++ {
		found := map[string]string{}
		for c := range g.rows[r-1] {
			title := g.at(c, r)
			if title == "" || len(title) > 80 {
				continue
			}
			seen = append(seen, title)
			role := headerRole(title)
			if role == "" {
				continue
			}
			if _, taken := found[role]; !taken {
				found[role] = columnName(c)
			}
		}
		for role, col := range o.Columns {
			found[role] = col
		}
		answers := slices.ContainsFunc([]string{"yes", "no", "na", "pending", "result"}, func(a string) bool { return found[a] != "" })
		if !answers {
			continue
		}
		// An unknown title over the longest text is the question column, as long as the row
		// is a header beyond doubt.
		if found["question"] == "" && (found["yes"] != "" && found["no"] != "") {
			if c := g.longestColumn(r, found); c >= 0 {
				found["question"] = columnName(c)
			}
		}
		if found["question"] != "" {
			return r, found, seen
		}
	}
	return 0, nil, seen
}

// longestColumn returns the column without a role whose cells below the header hold the most text.
func (g grid) longestColumn(header int, taken map[string]string) int {
	best, most := -1, 0
	for c := range g.rows[header-1] {
		if g.at(c, header) == "" || slices.Contains(slices.Collect(maps.Values(taken)), columnName(c)) {
			continue
		}
		total := 0
		for r := header + 1; r <= min(len(g.rows), header+30); r++ {
			total += len(g.at(c, r))
		}
		if total > most {
			best, most = c, total
		}
	}
	return best
}

func (g grid) questions(id string, header int, columns map[string]string) (Checklist, ImportReport) {
	form := map[string]string{}
	for role, col := range columns {
		switch role {
		case "question", "hint", "number", "required":
		default:
			form[role] = col
		}
	}
	list := Checklist{ID: id, Form: ChecklistForm{Sheet: g.sheet, HeaderRow: header, Columns: form}}
	report := ImportReport{Columns: columns, Formulas: g.formulas}
	col := func(role string) int {
		if c, ok := columns[role]; ok {
			return columnIndex(c)
		}
		return -1
	}
	question, number := col("question"), col("number")
	if number < 0 && question > 0 && g.numberedAt(question-1, header) {
		number = question - 1
	}
	answered := func(r int) bool {
		for role, c := range form {
			if role != "note" && role != "where" && role != "bug" && g.at(columnIndex(c), r) != "" {
				return true
			}
		}
		return false
	}
	// A row merged from the question across an answer column has no place for an answer.
	merged := func(r int) bool {
		m, ok := g.merged[r]
		if !ok || m[0] > question {
			return false
		}
		for role, c := range form {
			if i := columnIndex(c); role != "note" && i > question && i <= m[1] {
				return true
			}
		}
		return false
	}
	headerAgain := func(r int) bool {
		for _, c := range form {
			if v := g.at(columnIndex(c), r); v != "" && headerRole(v) != "" && len([]rune(v)) > 1 {
				return true
			}
		}
		return false
	}
	section, sections := "", map[string]bool{}
	for r := header + 1; r <= len(g.rows); r++ {
		text, no := g.at(question, r), g.at(number, r)
		if text == "" {
			// A heading often fills the number column of a merged row.
			if number >= 0 && len([]rune(no)) > 4 && !isNumber(no) {
				if summaryRow.MatchString(normalize(no)) {
					break
				}
				section = no
				sections[section] = true
			}
			continue
		}
		n := normalize(text)
		if summaryRow.MatchString(n) || summaryRow.MatchString(normalize(no)) {
			break
		}
		if addMoreRow.MatchString(strings.ToLower(text)) {
			report.Skipped = append(report.Skipped, SkippedRow{r, text, "sample row"})
			continue
		}
		if headerRole(text) == "question" && headerAgain(r) { // the header again, above the next part
			if no != "" && headerRole(no) == "" {
				section = no
				sections[section] = true
			}
			continue
		}
		if merged(r) || romanNumber.MatchString(no) || (number >= 0 && no == "" && !answered(r) && !bulletRow.MatchString(text)) {
			section = strings.TrimSpace(strings.TrimRight(no, ".)") + ". " + text)
			if no == "" {
				section = text
			}
			sections[section] = true
			continue
		}
		item := ChecklistItem{ID: fmt.Sprintf("%s-%03d", strings.ToUpper(id), len(list.Items)+1), Section: section, Row: r, Hint: g.at(col("hint"), r)}
		item.Text = strings.TrimSpace(strings.ReplaceAll(text, "(*)", ""))
		item.Inherit = strings.Contains(text, "(*)")
		req := strings.ToLower(g.at(col("required"), r))
		if mentionedCell.MatchString(req) || mentionedCell.MatchString(strings.ToLower(item.Hint)) {
			item.Expect = "mentioned"
		} else if optionalCell.MatchString(req) {
			item.Optional = true
		}
		if m := conditionalRow.FindString(strings.ToLower(norm.NFC.String(text + " " + item.Hint))); m != "" {
			item.Hint = strings.TrimSpace(item.Hint + "\n" + m)
			report.Skipped = append(report.Skipped, SkippedRow{r, item.Text, "needs when_answer"})
		}
		for role, c := range form {
			if role == "note" || role == "where" || role == "bug" {
				continue
			}
			ref := c + strconv.Itoa(r)
			if g.at(columnIndex(c), r) != "" && g.formulas[ref] == "" {
				report.StaleAnswers = append(report.StaleAnswers, ref)
			}
		}
		list.Items = append(list.Items, item)
	}
	report.Items, report.Sections = len(list.Items), len(sections)
	return list, report
}

// numberedAt reports whether an untitled column holds numbers below the header.
func (g grid) numberedAt(col, header int) bool {
	hits := 0
	for r := header + 1; r <= min(len(g.rows), header+12); r++ {
		if v := g.at(col, r); isNumber(v) || romanNumber.MatchString(v) {
			hits++
		}
	}
	return hits >= 2
}

var numbering = regexp.MustCompile(`^\d+(?:[.,]\d+)*[.)]?$`)

func isNumber(s string) bool { return numbering.MatchString(s) }
