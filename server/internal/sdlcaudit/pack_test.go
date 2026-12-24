package sdlcaudit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func built(t *testing.T, prev *Pack, from string, whole bool) *Pack {
	t.Helper()
	p, err := buildPack(prev, from, whole, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// numbers maps the text of every question to "list/number".
func numbers(p *Pack) map[string]string {
	out := map[string]string{}
	for _, f := range p.Files {
		for _, s := range f.Slots {
			if b, ok := bindingOf(f.Bindings, s.ID); ok && s.Kind == "question" {
				out[s.Label] = b.Target
			}
		}
	}
	return out
}

func questionBook(t *testing.T, questions ...string) string {
	t.Helper()
	rows := [][]any{{"CHECKLIST"}, {"Câu hỏi", "Kết quả", "Ghi chú"}}
	for _, q := range questions {
		rows = append(rows, []any{q})
	}
	return packDir(t, map[string]string{"list.xlsx": string(formBytes(t, rows, nil))})
}

const (
	askInput = "Tài liệu có mô tả đầu vao của mỗi chức năng?"
	askCodes = "Có danh sách đầy đủ các mã lỗi trả về?"
	askRoles = "Có nêu các vai trò được dùng hệ thống?"
)

func TestMoveKeepsTheIDOfARewordedQuestion(t *testing.T) {
	first := built(t, nil, questionBook(t, askInput, askCodes, askRoles), true)
	fixed := strings.Replace(askInput, "vao", "vào", 1)
	second := built(t, first, questionBook(t, askRoles, fixed, askCodes), true)
	was, is := numbers(first), numbers(second)
	if len(is) != 3 || is[fixed] == "" || is[fixed] != was[askInput] || is[askRoles] != was[askRoles] {
		t.Errorf("%v\n%v", was, is)
	}
}

func TestRemovedQuestionIDIsNeverReused(t *testing.T) {
	first := built(t, nil, questionBook(t, askInput, askCodes), true)
	second := built(t, first, questionBook(t, askInput), true)
	third := built(t, second, questionBook(t, askInput, askRoles), true)
	if got := numbers(third)[askRoles]; got == numbers(first)[askCodes] || got == "" {
		t.Error(got)
	}
}

func TestDiffPackIgnoresFileNames(t *testing.T) {
	first := built(t, nil, packDir(t, map[string]string{"a.md": "one", "b.md": "two"}), true)
	renamed := built(t, first, packDir(t, map[string]string{"2026/quy-dinh.md": "one", "b.md": "two"}), true)
	if d := changedFiles(first, renamed); len(d) != 0 {
		t.Errorf("%+v", d)
	}
	if _, err := os.Stat(filepath.Join(renamed.Dir, originalsFolder, "2026", "quy-dinh.md")); err != nil {
		t.Error(err)
	}
	partial := built(t, first, packDir(t, map[string]string{"b.md": "three"}), false)
	if d := changedFiles(first, partial); len(d) != 1 || d[0].Change != "changed" || len(partial.Files) != 2 {
		t.Errorf("%+v", d)
	}
}

func TestNewVersionOfTheDemoForms(t *testing.T) {
	first := built(t, nil, formsDir(t, "v1"), true)
	second := built(t, first, formsDir(t, "v2"), true)
	var got []string
	for _, c := range changedFiles(first, second) {
		got = append(got, c.ID+" "+c.Change)
	}
	slices.Sort(got)
	want := []string{"bien-ban-kiem-dinh changed", "checklist-bao-ve-du-lieu-ca-nhan added", "checklist-srs changed", "ket-qua-chuc-nang changed", "quy-che-kiem-dinh changed"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	was, is := numbers(first), numbers(second)
	same := func(before, after string) bool { return was[before] != "" && was[before] == is[after] }
	if !same("Mỗi chức năng có mô tả đầu vào và đầu ra?", "Mỗi chức năng có mô tả đầy đủ đầu vào và đầu ra?") || !same("Có người phê duyệt tài liệu?", "Có người phê duyệt của tài liệu?") {
		t.Errorf("a reworded question lost its number\n%v\n%v", was, is)
	}
	if same("Có yêu cầu lưu nhật ký tối thiểu 01 tháng?", "Có yêu cầu lưu nhật ký tối thiểu 03 tháng?") {
		t.Error("a new limit is a new question")
	}
}
