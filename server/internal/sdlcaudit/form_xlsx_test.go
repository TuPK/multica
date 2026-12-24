package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func formBytes(t *testing.T, rows [][]any, edit func(*excelize.File)) []byte {
	t.Helper()
	raw, err := os.ReadFile(workbook(t, rows, edit))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// cells reads "A1 B1 ..." of the first sheet; formula cells as "=...".
func cells(t *testing.T, raw []byte, refs ...string) []string {
	t.Helper()
	f, err := openXLSX(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := make([]string, len(refs))
	for i, ref := range refs {
		if fx, _ := f.GetCellFormula(f.GetSheetName(0), ref); fx != "" {
			out[i] = "=" + fx
			continue
		}
		out[i], _ = f.GetCellValue(f.GetSheetName(0), ref)
	}
	return out
}

func expect(t *testing.T, raw []byte, want map[string]string) {
	t.Helper()
	for ref, w := range want {
		if got := cells(t, raw, ref)[0]; got != w {
			t.Errorf("%s holds %q, want %q", ref, got, w)
		}
	}
}

var shopData = FormData{
	"product": FormData{"name": "Demo Shop", "version": "1.1.0", "baseline": ""},
	"items": []FormData{
		{"id": "URD", "status": StatusPass, "note": ""}, {"id": "SRS", "status": StatusFail, "note": "DOCS-001"}, {"id": "SAD", "status": StatusNotAssessed, "note": "chưa đọc được"},
	},
	"documents": []FormData{{"type": "URD", "state": "ok"}, {"type": "OA", "state": "missing"}},
	"functions": []FormData{{"name": "Tìm kiếm", "pass": 3.0, "fail": 0.0, "status": StatusPass}, {"name": "=1+1", "pass": 2.0, "fail": 1.0, "status": StatusFail}, {"name": "{{product.name}}", "pass": 1.5, "fail": 0.0, "status": StatusPass}},
	"empty":     []FormData{},
	"text":      FormData{"conclusion": "Cần sửa <b>\nrồi đo lại"},
}

func TestMarks(t *testing.T) {
	for mark, want := range map[string]string{
		"product.name": "Demo Shop", "product.baseline": "—", "result item:URD": "Đạt", "result item:URD,item:SRS": "Không đạt", "result item:SAD, item:URD": "Chưa xét",
		"has doc:URD": "Có", "has doc:OA": "Không", "note item:SRS": "DOCS-001", "text conclusion": "Cần sửa <b>\nrồi đo lại", "blank signatures": "",
		"tick item:URD PASS": "x", "tick item:SRS PASS": "", "tick item:SAD NEED_REVIEW|NOT_ASSESSED": "x",
	} {
		if got, err := shopData.render("{{"+mark+"}}", nil); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", mark, got, err, want)
		}
	}
	for _, mark := range []string{"", "product.nam", "result item:XXX", "result thing:URD", "text nope", "functions", ".name", "tick item:URD OK", "verdict override", "has URD"} {
		if got, err := shopData.render("{{"+mark+"}}", nil); err == nil {
			t.Errorf("{{%s}} gave %q", mark, got)
		}
	}
}

func TestUnknownMarkIsAnErrorThatNamesItsPlace(t *testing.T) {
	raw := formBytes(t, [][]any{{"Tên"}, {nil, "{{product.nam}}"}}, nil)
	if _, _, err := FillXLSX(raw, shopData); err == nil || !strings.Contains(err.Error(), "Sheet1!B2") || !strings.Contains(err.Error(), "product.nam") {
		t.Error(err)
	}
}

func TestXLSXRepeatedRow(t *testing.T) {
	raw := formBytes(t, [][]any{
		{"Sản phẩm {{product.name}} {{product.version}}"},
		{"Chức năng", "Đạt", "Hỏng", "Tổng"},
		{"{{#functions}}{{.name}}", "{{.pass}}", "{{.fail}}", nil, "x{{tick .status FAIL}}"},
		{"Cộng"},
		{"Ghi chú gộp"},
	}, func(f *excelize.File) {
		for cell, fx := range map[string]string{"D3": "B3+C3", "B4": "SUM(B3:B3)", "C4": "SUM(C$3:C3)"} {
			if err := f.SetCellFormula("Sheet1", cell, fx); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.MergeCell("Sheet1", "A5", "D6"); err != nil {
			t.Fatal(err)
		}
	})
	out, _, err := FillXLSX(raw, shopData)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{
		"A1": "Sản phẩm Demo Shop 1.1.0", "A3": "Tìm kiếm", "B3": "3", "D3": "=B3+C3", "E3": "x", "A4": "=1+1", "C4": "1", "D4": "=B4+C4", "E4": "xx",
		"A5": "{{product.name}}", "B5": "1.5", "D5": "=B5+C5", "A6": "Cộng", "B6": "=SUM(B3:B5)", "C6": "=SUM(C$3:C5)", "A7": "Ghi chú gộp",
	}) // A4 shows its text; as a formula it would show 2
	f, _ := openXLSX(out)
	defer f.Close()
	if fx, _ := f.GetCellFormula("Sheet1", "A4"); fx != "" {
		t.Errorf("project text became the formula %q", fx)
	}
	if sum, err := f.CalcCellValue("Sheet1", "B6"); err != nil || sum != "6.5" {
		t.Errorf("the total is %q %v", sum, err)
	}
	merged, _ := f.GetMergeCells("Sheet1")
	if len(merged) != 1 || merged[0].GetStartAxis() != "A7" || merged[0].GetEndAxis() != "D8" {
		t.Errorf("%v", merged)
	}
}

func TestEmptyListLeavesOneRow(t *testing.T) {
	out, _, err := FillXLSX(formBytes(t, [][]any{{"{{#empty}}{{.a}}", "{{.b}}"}, {"dưới"}}, nil), shopData)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"A1": emptyList, "B1": "", "A2": "dưới"})
}

func TestFillKeepsPicturesAndStyles(t *testing.T) {
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	raw := formBytes(t, [][]any{{"{{product.name}}"}}, func(f *excelize.File) {
		if err := f.AddPictureFromBytes("Sheet1", "C1", &excelize.Picture{Extension: ".png", File: pic.Bytes()}); err != nil {
			t.Fatal(err)
		}
		bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
		if err := f.SetCellStyle("Sheet1", "A1", "A1", bold); err != nil {
			t.Fatal(err)
		}
	})
	out, _, err := FillXLSX(raw, shopData)
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if got, ok := zipPart(zr, "xl/media/image1.png"); !ok || !bytes.Equal(got, pic.Bytes()) {
		t.Error("the picture is gone")
	}
	f, _ := openXLSX(out)
	defer f.Close()
	id, _ := f.GetCellStyle("Sheet1", "A1")
	if s, err := f.GetStyle(id); err != nil || !s.Font.Bold {
		t.Error("the style is gone")
	}
}

func TestScanFormListsMarksStaleAnswersAndFormulas(t *testing.T) {
	raw := formBytes(t, [][]any{{"{{product.name}}"}, {"STT", "Câu hỏi", "Yes", "No"}, {1, "Có bìa?", "x"}, {2, "Có ngày?"}, {nil, "Tổng cộng"}}, func(f *excelize.File) {
		_ = f.SetCellFormula("Sheet1", "C5", "COUNTIF(C3:C4,\"x\")")
	})
	s, err := ScanForm(raw)
	if err != nil || s.Kind != "xlsx" || len(s.Marks) != 1 || len(s.Stale) != 1 || s.Stale[0] != "Sheet1!C3" || len(s.Formulas) != 1 {
		t.Errorf("%+v %v", s, err)
	}
	if _, err := ScanForm([]byte("plain text")); err == nil {
		t.Error("a text file was read as a form")
	}
}
