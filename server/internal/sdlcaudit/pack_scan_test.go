package sdlcaudit

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/xuri/excelize/v2"
)

var buildForms = sync.OnceValues(func() (string, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return "", nil
	}
	dir, err := os.MkdirTemp("", "audit-forms")
	if err != nil {
		return "", err
	}
	return dir, exec.Command(node, "../../../e2e/sdlc-audit/forms.mjs", dir).Run()
})

// formsDir returns the folder with version 1 or 2 of the demo organisation's forms.
func formsDir(t *testing.T, version string) string {
	t.Helper()
	dir, err := buildForms()
	if err != nil {
		t.Fatal(err)
	}
	if dir == "" {
		t.Skip("node is not installed")
	}
	return filepath.Join(dir, version)
}

func scan(t *testing.T, name string, raw []byte) []Slot {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	slots, err := ScanSlots(file)
	if err != nil {
		t.Fatal(err)
	}
	return slots
}

func slotAt(t *testing.T, slots []Slot, place string) Slot {
	t.Helper()
	i := slices.IndexFunc(slots, func(s Slot) bool { return s.Place == place })
	if i < 0 {
		t.Fatalf("no slot at %s in %+v", place, slots)
	}
	return slots[i]
}

func kinds(slots []Slot) map[string]int {
	out := map[string]int{}
	for _, s := range slots {
		out[s.Kind]++
	}
	return out
}

func TestScanFindsSlotsInEachLayout(t *testing.T) {
	long := "Tài liệu có nêu đủ thông tin này không?"
	yesNo := scan(t, "a.xlsx", formBytes(t, [][]any{{"DANH SÁCH"}, {"", "Sản phẩm:", ""}, {"STT", "Câu hỏi", "Có", "Không"}, {"I", "Hình thức"}, {1, long + " A"}, {2, long + " B"}, {"", "Tổng cộng"}}, func(f *excelize.File) {
		if err := f.SetCellFormula("Sheet1", "C7", `COUNTIF(C5:C6,"x")`); err != nil {
			t.Fatal(err)
		}
	}))
	if k := kinds(yesNo); k["question"] != 2 || k["column"] != 4 || k["label"] != 1 || k["formula"] != 1 {
		t.Error(k)
	}
	if q := slotAt(t, yesNo, "Sheet1!B5"); q.Kind != "question" || q.Context != "I. Hình thức" {
		t.Errorf("%+v", q)
	}
	if s := slotAt(t, yesNo, "Sheet1!C2"); s.Label != "Sản phẩm:" {
		t.Errorf("%+v", s)
	}

	bare := scan(t, "b.xlsx", formBytes(t, [][]any{{"Tiêu chí", "Mức độ"}, {long + " A", "Bắt buộc"}, {long + " B", "Khuyến nghị"}}, nil))
	if k := kinds(bare); k["question"] != 2 {
		t.Error("a list without answer columns: ", k)
	}
	if q := slotAt(t, bare, "Sheet1!A3"); !q.Ask.Optional {
		t.Errorf("%+v", q.Ask)
	}

	table := scan(t, "c.xlsx", formBytes(t, [][]any{{"BẢNG KẾT QUẢ"}, {}, {"STT", "Tên chức năng", "Đạt", "Không đạt"}, {1, "Mẫu", 3, 0}, {"Tổng cộng", "", "=SUM(C4:C4)"}}, func(f *excelize.File) {
		v := excelize.NewDataValidation(true)
		v.Sqref = "C4:C9"
		if err := v.SetDropList([]string{"Đạt", "Không đạt"}); err != nil {
			t.Fatal(err)
		}
		if err := f.AddDataValidation("Sheet1", v); err != nil {
			t.Fatal(err)
		}
	}))
	if k := kinds(table); k["question"] != 0 || k["table"] != 1 || k["column"] != 4 {
		t.Error(k)
	}
	if c := slotAt(t, table, "Sheet1!C3"); !c.Prefilled || !slices.Equal(c.Options, []string{"Đạt", "Không đạt"}) {
		t.Errorf("%+v", c)
	}

	body := wp("Kết quả", "") +
		`<w:tbl><w:tr>` + wc("Hạng mục", 1) + wc("Kết quả", 1) + wc("Ghi chú", 1) + `</w:tr><w:tr>` + wc("Hồ sơ", 3) + `</w:tr><w:tr>` + wc("Đặc tả yêu cầu", 1) + wc("Đạt", 1) + wc("", 1) + `</w:tr></w:tbl>` +
		`<w:sdt><w:sdtPr><w:alias w:val="Phiên bản"/><w:showingPlcHdr/></w:sdtPr><w:sdtContent>` + wp("Bấm để nhập", "") + `</w:sdtContent></w:sdt>` +
		wp("Đơn vị: ………………", "")
	word := scan(t, "d.docx", docx(t, body, map[string]string{"word/header1.xml": `<w:hdr xmlns:w="` + wordNS + `">` + wp("Mã số: &lt;mã số&gt;", "") + `</w:hdr>`}))
	if c := slotAt(t, word, "document#t1r3c2"); c.Label != "Đặc tả yêu cầu" || c.Context != "Kết quả / Hồ sơ / Kết quả" || !c.Prefilled {
		t.Errorf("%+v", c)
	}
	var found []string
	for _, s := range word {
		if s.Kind == "placeholder" {
			found = append(found, s.Label)
		}
	}
	slices.Sort(found)
	if !slices.Equal(found, []string{"Mã số: <mã số>", "Phiên bản", "Đơn vị:"}) {
		t.Errorf("%q", found)
	}
}

func wc(text string, span int) string {
	return `<w:tc><w:tcPr><w:gridSpan w:val="` + string(rune('0'+span)) + `"/></w:tcPr>` + wp(text, "") + `</w:tc>`
}

func TestPrefilledAnswersAreMarked(t *testing.T) {
	dir := formsDir(t, "v1")
	slots, err := ScanSlots(filepath.Join(dir, "Checklist SRS.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	for place, want := range map[string]bool{"Checklist!C6": true, "Checklist!D6": true, "Checklist!E6": false, "Checklist!C3": true, "Checklist!C2": false} {
		if s := slotAt(t, slots, place); s.Prefilled != want {
			t.Errorf("%s (%s) prefilled: %v", place, s.Label, s.Prefilled)
		}
	}
}

func TestSameLabelTwiceStaysApart(t *testing.T) {
	slots := scan(t, "a.docx", docx(t, wt([]string{"Mã", "Nội dung", "Ghi chú"}, []string{"", "", ""})+wt([]string{"Bên", "Ý kiến", "Ghi chú"}, []string{"", "", ""}), nil))
	var ids []string
	for _, s := range slots {
		if s.Label == "Ghi chú" {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) != 2 || ids[0] == ids[1] || !strings.HasPrefix(ids[1], ids[0]) {
		t.Error(ids)
	}
}

func TestScanOriginalsCountsACopyOnce(t *testing.T) {
	dir := packDir(t, map[string]string{"a.docx": "one", "copy/b.docx": "one", "c.xlsx": "two", "~$a.docx": "lock", ".hidden.docx": "no", "logo.png": "no"})
	list, err := ScanOriginals(dir)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
