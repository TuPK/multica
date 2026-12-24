package sdlcaudit

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// bindAll gives every slot a meaning that names it, so that a wrong move shows.
func bindAll(slots []Slot) []Binding {
	var out []Binding
	for _, s := range slots {
		out = append(out, Binding{Slot: s.ID, Use: "field", Target: s.signature(), By: "agent", State: "ok"})
	}
	return out
}

func checkMove(t *testing.T, name string, before, after []Slot) MoveReport {
	t.Helper()
	r := MoveBindings(bindAll(before), before, after)
	now := indexSlots(after)
	for _, b := range r.Kept {
		if b.State == "ok" && normalize(strings.Split(b.Target, "\x00")[1]) != normalize(now[b.Slot].Label) {
			t.Errorf("%s: the meaning of %q landed on %q", name, b.Target, now[b.Slot].Label)
		}
	}
	return r
}

func editWorkbook(t *testing.T, raw []byte, edit func(f *excelize.File)) []byte {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	edit(f)
	out, err := saveXLSX(f)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSignatureIgnoresPosition(t *testing.T) {
	for _, name := range []string{"Checklist SRS.xlsx", "Ket qua chuc nang.xlsx"} {
		raw := readFile(t, filepath.Join(formsDir(t, "v1"), name))
		before := scan(t, name, raw)
		after := scan(t, name, editWorkbook(t, raw, func(f *excelize.File) {
			sheet := f.GetSheetName(0)
			for _, err := range []error{f.InsertRows(sheet, 2, 3), f.InsertCols(sheet, "A", 2), f.SetSheetName(sheet, "Tên khác")} {
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.NewSheet("Bìa"); err != nil {
				t.Fatal(err)
			}
			if err := f.MoveSheet("Bìa", "Tên khác"); err != nil {
				t.Fatal(err)
			}
		}))
		if r := checkMove(t, name, before, after); len(r.Removed)+len(r.Added)+len(r.Reworded) > 0 {
			t.Errorf("%s: removed %+v added %+v", name, r.Removed, r.Added)
		}
	}
}

// The questions of two sheets that read the same must follow their own sheet.
func TestSwappedSheetsKeepTheirQuestions(t *testing.T) {
	sheet := func(title, own string) [][]any {
		return [][]any{{title}, {"STT", "Câu hỏi", "Có", "Không"}, {"I", "Hình thức"}, {1, "Trang bìa có đủ tên và phiên bản?"}, {"II", "Nội dung"}, {1, own}}
	}
	a, b := sheet("CHECKLIST", "Đặc tả có nêu mọi yêu cầu của người dùng?"), sheet("CHECKLIST", "Thiết kế có nêu mọi thành phần của hệ thống?")
	before, after := scan(t, "a.xlsx", twoSheets(t, a, b)), scan(t, "a.xlsx", twoSheets(t, b, a))
	for _, p := range pairSlots(before, after) {
		x, y := strings.Split(p.Before.Place, "!")[0], strings.Split(p.After.Place, "!")[0]
		if x == y {
			t.Errorf("%s %q stayed on %s", p.Before.Kind, p.Before.Label, x)
		}
	}
}

func twoSheets(t *testing.T, a, b [][]any) []byte {
	t.Helper()
	return editWorkbook(t, formBytes(t, a, nil), func(f *excelize.File) {
		if _, err := f.NewSheet("Sheet2"); err != nil {
			t.Fatal(err)
		}
		for r, row := range b {
			if err := f.SetSheetRow("Sheet2", fmt.Sprintf("A%d", r+1), &row); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestSignatureDriftOnEveryFixtureForm(t *testing.T) {
	for _, version := range []string{"v1", "v2"} {
		list, err := ScanOriginals(formsDir(t, version))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range list {
			raw := readFile(t, filepath.Join(formsDir(t, version), filepath.FromSlash(o.File)))
			if !hasExt(o.File, ".xlsx") {
				before := scan(t, filepath.Base(o.File), raw)
				if r := checkMove(t, o.File, before, scan(t, filepath.Base(o.File), raw)); len(r.Added) > 0 {
					t.Error(o.File, r.Added)
				}
				continue
			}
			before := scan(t, "a.xlsx", raw)
			for seed := range uint64(50) {
				rnd := rand.New(rand.NewPCG(seed, 1))
				after := scan(t, "a.xlsx", editWorkbook(t, raw, func(f *excelize.File) {
					sheet := f.GetSheetList()[rnd.IntN(f.SheetCount)]
					rows, _ := f.GetRows(sheet)
					for range 1 + rnd.IntN(4) {
						at := 1 + rnd.IntN(len(rows))
						switch rnd.IntN(4) {
						case 0:
							_ = f.InsertRows(sheet, at, 1+rnd.IntN(2))
						case 1:
							_ = f.InsertCols(sheet, columnName(rnd.IntN(3)), 1)
						case 2:
							_ = f.RemoveRow(sheet, at)
						case 3:
							_ = f.DuplicateRowTo(sheet, at, len(rows)+1)
						}
					}
				}))
				checkMove(t, fmt.Sprintf("%s seed %d", o.File, seed), before, after)
			}
		}
	}
}

func questionsOf(texts ...string) []Slot {
	var out []Slot
	for _, t := range texts {
		out = append(out, Slot{Kind: "question", Label: t, Context: "I. Nội dung"})
	}
	identify(out)
	return out
}

func TestMoveNeverJoinsDifferentLimits(t *testing.T) {
	for _, pair := range [][2]string{
		{"Hệ thống lưu nhật ký truy cập tối thiểu 01 tháng?", "Hệ thống lưu nhật ký truy cập tối thiểu 03 tháng?"},
		{"Hệ thống có lưu mật khẩu người dùng dạng rõ", "Hệ thống không lưu mật khẩu người dùng dạng rõ"},
		{"Tỷ lệ ca kiểm thử đạt từ 95% trở lên?", "Tỷ lệ ca kiểm thử đạt từ 98% trở lên?"},
		{"Thời gian đáp ứng của hệ thống < 2 giây", "Thời gian đáp ứng của hệ thống > 2 giây"},
		{"Bản sao lưu được giữ tối đa 30 ngày", "Bản sao lưu được giữ tối thiểu 30 ngày"},
		{"The system must log every sign-in attempt", "The system must not log every sign-in attempt"},
	} {
		before, after := questionsOf(pair[0]), questionsOf(pair[1])
		if r := MoveBindings(bindAll(before), before, after); len(r.Kept) != 0 || len(r.Added) != 1 || len(r.Removed) != 1 {
			t.Errorf("%q was taken for %q", pair[1], pair[0])
		}
	}
}

func TestMoveMarksARewordedQuestion(t *testing.T) {
	before := questionsOf("Tài liệu có mô tả đầu vao và đầu ra của mỗi chức năng?", "Có danh sách mã lỗi?")
	after := questionsOf("Có danh sách mã lỗi?", "Tài liệu có mô tả đầu vào và đầu ra của mỗi chức năng?")
	r := MoveBindings(bindAll(before), before, after)
	if len(r.Kept) != 2 || len(r.Reworded) != 1 || r.Kept[0].Slot != after[1].ID || r.Kept[0].State != "reworded" || r.Kept[1].State != "ok" {
		t.Errorf("%+v", r)
	}
}

func TestOldFormatsWithoutAConverterAreUnreadable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := convertOld("a.xls", t.TempDir()); err == nil || !strings.Contains(err.Error(), "save the file as .xlsx") {
		t.Error(err)
	}
}

func TestSimilarity(t *testing.T) {
	if s := similarity("abcd", "bcde"); s != 0.75 {
		t.Error(s)
	}
	if !slices.Equal(limits("Tối thiểu 02 ngày, không quá 5%"), []string{"02", "5", "tối thiểu", "không", "%"}) {
		t.Error(limits("Tối thiểu 02 ngày, không quá 5%"))
	}
}
