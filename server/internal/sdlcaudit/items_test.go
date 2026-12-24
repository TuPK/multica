package sdlcaudit

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestDefaultItemsCoverEveryCriterion(t *testing.T) {
	c, err := LoadCriteria("")
	if err != nil {
		t.Fatal(err)
	}
	owned := map[string]bool{}
	required := 0
	for _, i := range c.Items {
		for _, k := range i.Criteria {
			owned[k] = true
		}
		if i.Required {
			required++
		}
	}
	for _, k := range c.Criteria {
		if !owned[k.ID] {
			t.Errorf("%s belongs to no item", k.ID)
		}
	}
	if required != 10 {
		t.Errorf("%d required items, want 10", required)
	}
	if _, q, ok := c.Questions("install#III"); !ok || len(q) != 5 {
		t.Errorf("install#III has %d questions", len(q))
	}
	if _, q, _ := c.Questions("install#I"); len(q) != 6 {
		t.Errorf("install#I must not match II or III: %d", len(q))
	}
}

func TestProblemsNamesBrokenReferences(t *testing.T) {
	c, err := LoadCriteria(packDir(t, map[string]string{
		"items.yaml": "items: [{ id: I1, name: n, kind: document, area: docs, checklists: [nope] }, { id: I2, name: n, kind: odd, area: docs }]",
		"forms.yaml": "forms: [{ id: F1, kind: checklist, output: a.xlsx, header: { ZZZ: product.name } }, { id: F2, kind: docx, output: ../b.docx }]",
		"checklists/k.yaml": `id: k
form: { columns: { yes: C, maybe: D } }
items:
  - { id: K-1, text: a, row: 5 }
  - { id: K-2, text: b, row: 5, when_answer: { K-9: "yes" } }
`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Problems()
	for _, want := range [][]string{{"I1", "nope"}, {"I2", "odd"}, {"F1", "ZZZ"}, {"F2", "output"}, {"K-2", "K-9"}, {"row 5"}, {"maybe"}} {
		if !hasProblem(p, want...) {
			t.Errorf("no problem names %v in:\n%s", want, strings.Join(p, "\n"))
		}
	}
}

func TestExcludedItemNamesItsCondition(t *testing.T) {
	c := Criteria{Items: []AuditItem{{ID: "A"}, {ID: "B", When: []string{"deployment=on_premise"}}, {ID: "C", SkipWhen: []string{"supplier=external"}}}}
	got, excluded := c.ApplicableItems(mustProfile(t, "scope: { deployment: shared, supplier: external }"))
	if len(got) != 1 || !strings.Contains(excluded["B"], "deployment=on_premise") || !strings.Contains(excluded["C"], "supplier=external") {
		t.Errorf("applicable %v, excluded %v", got, excluded)
	}
}

// workbook writes rows from A1 on and returns the file.
func workbook(t *testing.T, rows [][]any, edit func(*excelize.File)) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range rows {
		for j, v := range row {
			if v == nil {
				continue
			}
			if err := f.SetCellValue("Sheet1", cellName(j, i+1), v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if edit != nil {
		edit(f)
	}
	file := filepath.Join(t.TempDir(), "form.xlsx")
	if err := f.SaveAs(file); err != nil {
		t.Fatal(err)
	}
	return file
}

func importList(t *testing.T, file string) (Checklist, ImportReport) {
	t.Helper()
	l, r, err := ImportChecklistXLSX(file, ImportOptions{ID: "k"})
	if err != nil {
		t.Fatal(err)
	}
	return l, r
}

func TestImportFindsTheHeaderInEachLayout(t *testing.T) {
	for name, c := range map[string]struct {
		rows    [][]any
		columns string
		items   int
	}{
		"yes no na with title rows": {[][]any{{"CHECKLIST"}, {"Sản phẩm:", ""}, {"STT", "Câu hỏi", "Yes", "No", "N/A", "Ghi chú"}, {"I", "Hình thức"}, {1, "Có bìa?"}, {2, "Có ngày?"}}, "C D E F", 2},
		"one answer column":         {[][]any{{"No.", "Nội dung", "Kết quả", "Note"}, {"1", "Có bìa?"}, {"2", "Có ngày?"}, {"3", "Có tên?"}}, "C D", 3},
		"pass fail pending":         {[][]any{{"Tiêu chí", "Đạt", "Không đạt", "Chưa xét", "Nhận xét"}, {"Có dự phòng?"}, {"Có giám sát?"}}, "B C D E", 2},
		"untitled number column":    {[][]any{{nil, "Hạng mục", "Đạt", "Không đạt"}, {"I", "Chung"}, {1, "Có bìa?"}, {2, "Có ngày?"}}, "C D", 2},
	} {
		l, _ := importList(t, workbook(t, c.rows, nil))
		cols := []string{}
		for _, v := range l.Form.Columns {
			cols = append(cols, v)
		}
		slices.Sort(cols)
		if strings.Join(cols, " ") != c.columns || len(l.Items) != c.items {
			t.Errorf("%s: columns %v items %d", name, l.Form.Columns, len(l.Items))
		}
	}
}

func TestImportKeepsSourceRows(t *testing.T) {
	file := workbook(t, [][]any{{"STT", "Câu hỏi", "Có", "Không"}, {"I", "Nội dung"}, {1, "Có bìa?"}, {}, {2, "Mô hình mạng (*)"}}, nil)
	l, r := importList(t, file)
	again, _ := importList(t, file)
	if l.Items[1].Row != 5 || l.Items[1].ID != "K-002" || again.Items[1].ID != "K-002" || r.Sections != 1 {
		t.Errorf("%+v", l.Items)
	}
	if l.Items[1].Text != "Mô hình mạng" || !l.Items[1].Inherit || l.Items[0].Section != "I. Nội dung" {
		t.Errorf("%+v", l.Items)
	}
}

func TestImportReportsStaleAnswersAndFormulas(t *testing.T) {
	file := workbook(t, [][]any{{"STT", "Câu hỏi", "Có", "Không"}, {1, "Có bìa?", "x"}, {2, "Có ngày?", nil, "x"}, {nil, "Tổng kết"}}, func(f *excelize.File) {
		_ = f.SetCellFormula("Sheet1", "C5", `COUNTIF(C2:C3,"x")`)
	})
	_, r := importList(t, file)
	slices.Sort(r.StaleAnswers)
	if strings.Join(r.StaleAnswers, " ") != "C2 D3" || r.Formulas["C5"] == "" {
		t.Errorf("%+v", r)
	}
}

func TestImportTellsHeadingsFromQuestions(t *testing.T) {
	l, _ := importList(t, workbook(t, [][]any{
		{"Checklist kiểm tra kịch bản", "Có", "Không", "Ghi chú"}, // no known word for the question column
		{"Hình thức"},
		{"Có trang bìa ghi tên sản phẩm?"},
		{"Nội dung"},
		{"Có mô tả giao dịch?", "x"},
	}, func(f *excelize.File) {
		_ = f.MergeCell("Sheet1", "A2", "D2")
		_ = f.MergeCell("Sheet1", "A4", "D4")
	}))
	if len(l.Items) != 2 || l.Items[0].Section != "Hình thức" || l.Items[1].Section != "Nội dung" {
		t.Errorf("%+v", l.Items)
	}
	l, _ = importList(t, workbook(t, [][]any{
		{"Mã", "Hạng mục", "Trạng thái"}, {"A-1", "Kiểm tra cổng", "Chưa"}, {"Phần cấu hình", "Hạng mục", "Trạng thái"}, {"B-1", "Kiểm tra quyền", "Chưa"},
	}, nil))
	if len(l.Items) != 2 || l.Items[1].Section != "Phần cấu hình" {
		t.Errorf("repeated header: %+v", l.Items)
	}
}

func TestImportStopsAtTheSummaryRows(t *testing.T) {
	l, _ := importList(t, workbook(t, [][]any{{"STT", "Câu hỏi", "Có", "Không"}, {1, "Có bìa?"}, {nil, "<Add more items>"}, {nil, "Tổng kết"}, {nil, "Số mục đạt"}, {9, "Chữ ký"}}, nil))
	if len(l.Items) != 1 {
		t.Errorf("%+v", l.Items)
	}
}

func TestImportReadsMentionedAndFlagsConditionalRows(t *testing.T) {
	l, r := importList(t, workbook(t, [][]any{
		{"STT", "Câu hỏi", "Mức độ", "Có", "Không"},
		{1, "Có dùng cân bằng tải?", "Câu trả lời có thể là có hoặc không"},
		{2, "Nếu mục 1 trả lời có, có nêu cấu hình?", "Bắt buộc"},
		{3, "Có sơ đồ?", "Khuyến nghị"},
	}, nil))
	if l.Items[0].Expect != "mentioned" || !l.Items[2].Optional || l.Items[1].Optional {
		t.Errorf("%+v", l.Items)
	}
	if len(r.Skipped) != 1 || r.Skipped[0].Row != 3 || r.Skipped[0].Reason != "needs when_answer" {
		t.Errorf("%+v", r.Skipped)
	}
}

func TestImportWithoutAQuestionColumnNamesTheHeadersSeen(t *testing.T) {
	_, _, err := ImportChecklistXLSX(workbook(t, [][]any{{"Máy chủ", "CPU"}, {"app-1", 4}}, nil), ImportOptions{ID: "k"})
	if err == nil || !strings.Contains(err.Error(), "Máy chủ") {
		t.Errorf("error = %v", err)
	}
}
