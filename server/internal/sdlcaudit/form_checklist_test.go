package sdlcaudit

import (
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// yesNoForm has questions on rows 3 to 5 and totals on row 6.
func yesNoForm(t *testing.T, edit func(*excelize.File)) ([]byte, Checklist) {
	t.Helper()
	raw := formBytes(t, [][]any{
		{"Phiếu"},
		{"STT", "Câu hỏi", "Yes", "No", "N/A", "Ghi chú"},
		{1, "Có bìa?", "x"}, {2, "Có ngày?", nil, nil, "x", "xem mục 1"}, {3, "Có cân bằng tải?"},
		{nil, "Tổng cộng"},
	}, edit)
	list, _ := importList(t, workbook(t, [][]any{
		{"Phiếu"},
		{"STT", "Câu hỏi", "Yes", "No", "N/A", "Ghi chú"},
		{1, "Có bìa?"}, {2, "Có ngày?"}, {3, "Có cân bằng tải?"},
	}, nil))
	list.ID = "k"
	return raw, list
}

func reply(item, value, status string) Answer {
	return Answer{Checklist: "k", Item: item, Value: value, Status: status}
}

func TestStaleAnswersAreCleared(t *testing.T) {
	raw, list := yesNoForm(t, nil)
	no := reply("K-001", "no", StatusFail)
	no.FindingID, no.Reason = "DOCS-007", "trang bìa thiếu ngày"
	out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{no, reply("K-002", "yes", StatusPass)}, shopData, map[string]string{"A1": "product.name"})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"A1": "Demo Shop", "C3": "", "D3": "x", "F3": "DOCS-007: trang bìa thiếu ngày", "C4": "x", "E4": "", "F4": "xem mục 1", "F5": "Chưa xét", "C5": "", "D5": "", "E5": ""})
}

func TestOpenAnswerIsNeverPassOrNA(t *testing.T) {
	open := reply("Q", "", StatusNotAssessed)
	open.Reason = "không đọc được"
	for name, c := range map[string]struct {
		columns, labels map[string]string
		want            map[string]string
	}{
		"yes no na":         {map[string]string{"yes": "B", "no": "C", "na": "D", "note": "E"}, nil, map[string]string{"B1": "", "C1": "", "D1": "", "E1": "Chưa xét: không đọc được"}},
		"pending column":    {map[string]string{"yes": "B", "no": "C", "pending": "D", "note": "E"}, nil, map[string]string{"B1": "", "C1": "", "D1": "x", "E1": "không đọc được"}},
		"result column":     {map[string]string{"result": "B", "note": "E"}, nil, map[string]string{"B1": "", "E1": "Chưa xét: không đọc được"}},
		"result with label": {map[string]string{"result": "B", "note": "E"}, map[string]string{StatusNotAssessed: "Pending"}, map[string]string{"B1": "Pending", "E1": "không đọc được"}},
	} {
		raw := formBytes(t, [][]any{{"Câu hỏi", "x", "x", "x"}}, nil)
		list := Checklist{ID: "k", Form: ChecklistForm{Columns: c.columns, Labels: c.labels}, Items: []ChecklistItem{{ID: "Q", Text: "a", Row: 1}}}
		out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{open}, shopData, nil)
		if err != nil {
			t.Fatal(name, err)
		}
		t.Run(name, func(t *testing.T) { expect(t, out, c.want) })
	}
}

func TestAnswersInOneResultColumn(t *testing.T) {
	raw := formBytes(t, [][]any{{"a"}, {"b"}, {"c"}, {"d"}}, nil)
	list := Checklist{ID: "k", Form: ChecklistForm{Columns: map[string]string{"result": "B", "note": "C", "bug": "D", "where": "E"}, Labels: map[string]string{StatusPass: "OK"}}}
	for i, id := range []string{"Q1", "Q2", "Q3", "Q4"} {
		list.Items = append(list.Items, ChecklistItem{ID: id, Row: i + 1})
	}
	fail, silent, na := reply("Q2", "no", StatusFail), reply("Q3", "", StatusFail), reply("Q4", "na", StatusNotApplicable)
	fail.FindingID, silent.FindingID, na.Reason = "F-1", "F-2", "không dùng"
	pass := reply("Q1", "no", StatusPass)
	pass.Where = "SRS, 2.1"
	out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{pass, fail, silent, na}, shopData, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"B1": "OK", "E1": "SRS, 2.1", "B2": "Không đạt", "D2": "F-1", "B3": "Không đạt", "C3": notMentioned + " (F-2)", "B4": "N/A", "C4": "không dùng"})
}

func TestPassingNoIsWrittenAsNo(t *testing.T) {
	raw, list := yesNoForm(t, nil)
	out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{reply("K-003", "no", StatusPass)}, shopData, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"C5": "", "D5": "x"})
}

func TestFormulaThatMissesARowIsNamed(t *testing.T) {
	raw, list := yesNoForm(t, func(f *excelize.File) {
		_ = f.SetCellFormula("Sheet1", "C6", `COUNTIF(C$4:C5,"x")`)
		_ = f.SetCellFormula("Sheet1", "D6", `COUNTIF(D3:D5,"x")`)
	})
	out, warnings, err := FillChecklist(raw, []Checklist{list}, nil, shopData, nil)
	if err != nil || len(warnings) != 1 || warnings[0].Place != "Sheet1!C6" || !strings.Contains(warnings[0].Message, "row 3") {
		t.Errorf("%+v %v", warnings, err)
	}
	expect(t, out, map[string]string{"D6": `=COUNTIF(D3:D5,"x")`})
}

func TestTotalsOfWholeSectionsAreFine(t *testing.T) {
	list := Checklist{Form: ChecklistForm{Columns: map[string]string{"yes": "C"}}, Items: []ChecklistItem{{ID: "1", Section: "A", Row: 3}, {ID: "2", Section: "A", Row: 4}, {ID: "3", Section: "B", Row: 6}, {ID: "4", Section: "B", Row: 7}}}
	for fx, want := range map[string]int{"COUNTIF(C3:C4,1)": 0, "COUNTIF(C6:C7,1)": 0, "COUNTIF(C3:C7,1)": 0, "COUNTIF(C3:C6,1)": 1, "COUNTIF(C4:C4,1)": 0, "COUNTIF(B4:B7,1)": 0, "SUM(C8:C9)": 0} {
		if got := shortFormulas("S", map[string]string{"C9": fx}, list); len(got) != want {
			t.Errorf("%s: %+v", fx, got)
		}
	}
}

func TestSubjectColumnsAreFilledApart(t *testing.T) {
	raw := formBytes(t, [][]any{{"a"}, {"b"}}, nil)
	list := Checklist{ID: "k", Form: ChecklistForm{Columns: map[string]string{"result@doc": "B", "result@real": "C", "note": "D"}}, Items: []ChecklistItem{{ID: "Q1", Row: 1}, {ID: "Q2", Row: 2, PerSystem: true}}}
	doc, real, both := reply("Q1", "yes", StatusPass), reply("Q1", "no", StatusFail), reply("Q2", "yes", StatusPass)
	doc.Subject, real.Subject, real.FindingID = "doc", "real", "F-1"
	out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{doc, real, both}, shopData, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"B1": "Đạt", "C1": "Không đạt", "D1": "real: F-1", "B2": "Đạt", "C2": "Đạt"})
}

func TestQuotedMarkInAnAnswerStaysText(t *testing.T) {
	raw, list := yesNoForm(t, nil)
	a := reply("K-001", "no", StatusFail)
	a.Reason = "còn {{product.name}} và =1+1"
	out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{a}, shopData, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"F3": "còn {{product.name}} và =1+1"})
}

func TestChecklistWithoutATemplateIsBuilt(t *testing.T) {
	list := Checklist{ID: "k", Name: "Đặc tả: yêu cầu [nháp] có tên rất dài để cắt", Items: []ChecklistItem{{ID: "Q1", Section: "Hình thức", Text: "Có bìa?"}, {ID: "Q2", Section: "Hình thức", Text: "Có ngày?"}}}
	same := list
	same.ID = "k2"
	a := reply("Q1", "yes", StatusPass)
	a.Where = "SRS, 1"
	out, _, err := FillChecklist(nil, []Checklist{list, same}, []Answer{a, reply("Q2", "", StatusNotAssessed)}, shopData, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := openXLSX(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, _ := f.GetRows(f.GetSheetName(0))
	text := ""
	for _, r := range rows {
		text += strings.Join(r, "|") + "\n"
	}
	for _, want := range []string{"Hình thức", "Q1|Có bìa?|x||||SRS, 1", "Q2|Có ngày?||||x"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if len(f.GetSheetList()) != 2 {
		t.Error(f.GetSheetList())
	}
	// The tool can read back what it built.
	if s, err := ScanForm(out); err != nil || len(s.Stale) != 4 {
		t.Errorf("%+v %v", s, err)
	}
}

func TestListWithoutAnswerColumnsGetsThem(t *testing.T) {
	raw := formBytes(t, [][]any{{"STT", "Câu hỏi"}, {1, "Có bìa?"}, {2, "Có ngày?"}}, nil)
	list := Checklist{ID: "k", Form: ChecklistForm{HeaderRow: 1}, Items: []ChecklistItem{{ID: "Q1", Row: 2}, {ID: "Q2", Row: 3}}}
	out, _, err := FillChecklist(raw, []Checklist{list}, []Answer{reply("Q1", "yes", StatusPass)}, shopData, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"C1": "Kết quả", "D1": "Ghi chú", "C2": "Đạt", "C3": "", "D3": "Chưa xét"})
}
