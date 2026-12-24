package sdlcaudit

import (
	"slices"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func textDoc(path, typ string, sections ...string) Document {
	d := Document{Path: path, Type: typ, SHA256: path}
	for i := 0; i+1 < len(sections); i += 2 {
		d.Sections = append(d.Sections, Section{ID: string(rune('1' + i/2)), Heading: sections[i], Text: sections[i+1]})
	}
	return d
}

func TestTraceFindsOrphansBothWays(t *testing.T) {
	types := []DocumentType{{ID: "URD"}, {ID: "SRS", LinksTo: []string{"URD"}}, {ID: "SAD", LinksTo: []string{"SRS"}}, {ID: "UM", LinksTo: []string{"SRS"}}, {ID: "TESTCASE", LinksTo: []string{"SRS"}}}
	tr := BuildTrace([]Document{
		textDoc("srs", "SRS", "Yêu cầu", "FR-01 a\nFR-02 b\nFR-09 SRS 1.0.0\nFR 10 c"),
		textDoc("sad", "SAD", "Thiết kế", "fr-01, FR-01 and FR-02, FR-09, FR-10"),
		textDoc("um", "UM", "Dùng", "không có mã"),
		textDoc("tc", "TESTCASE", "Ca", "TC-01\tFR-01\nTC-02\tFR_02\nTC-10\tFR-10\nTC-21\tFR-99"),
	}, types, nil)
	var got []string
	for _, o := range tr.Orphans {
		got = append(got, o.Kind+" "+o.ID+" "+o.Type)
	}
	want := []string{"undefined FR-99 TESTCASE", "unlinked FR UM", "gap FR-09 TESTCASE"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if tr.Orphans[0].Line != "TC-21\tFR-99" || tr.Rows[len(tr.Rows)-1].ID != "FR-99" || tr.Rows[0].Home != "SRS" {
		t.Errorf("%+v", tr)
	}
}

func searchRun(t *testing.T, docs ...Document) *Run {
	t.Helper()
	r := &Run{Dir: t.TempDir()}
	if err := r.loadCriteria(); err != nil {
		t.Fatal(err)
	}
	if err := r.writeDocuments("docs", docs); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSearchMatchesBothUnicodeForms(t *testing.T) {
	r := searchRun(t, textDoc("a", "SRS", "A", norm.NFD.String("Khách hủy đơn")), textDoc("b", "SRS", "B", norm.NFC.String("Khách hủy đơn")))
	for _, q := range []string{norm.NFC.String("hủy đơn"), norm.NFD.String("hủy đơn")} {
		rec, err := r.Search([]string{"SRS"}, []string{q})
		if err != nil || rec.Total != 2 || rec.Read != 2 {
			t.Errorf("%+v %v", rec, err)
		}
	}
}

func TestSearchIgnoresCaseAndLineBreaks(t *testing.T) {
	r := searchRun(t, textDoc("a", "SRS", "A", "dòng đầu\n\nCho phép HỦY\n  đơn hàng"))
	rec, err := r.Search([]string{"docs"}, []string{"Hủy đơn"})
	if err != nil || rec.Total != 1 || rec.Hits[0].Text != "Cho phép HỦY" {
		t.Errorf("%+v %v", rec, err)
	}
	again, _ := r.Search([]string{"docs"}, []string{"Hủy đơn"})
	if again.ID != rec.ID {
		t.Errorf("ids %s and %s", again.ID, rec.ID)
	}
	if _, err := r.Search([]string{"KHAC"}, []string{"Hủy đơn"}); err == nil {
		t.Error("an unknown scope must not look like an empty result")
	}
}

func TestSearchCodeGivesLinesAndMasksSecrets(t *testing.T) {
	r := start(t, InitOptions{Repos: map[string]string{"shop": repo(t, map[string]string{"SRS.md": srs, "src/a.js": "// one\napp.post('/cancel')\nconst apiKey = 'live-1234abcd'\n"})}})
	rec, err := r.Search([]string{"code"}, []string{"/cancel", "apiKey"})
	if err != nil || len(rec.Hits) != 2 || rec.Hits[0].Line != 2 || rec.Hits[1].Text != "const apiKey = '****'" {
		t.Errorf("%+v %v", rec, err)
	}
	if _, err := r.Search([]string{"code:baseline"}, []string{"/cancel"}); err == nil {
		t.Error("a missing baseline must be an error")
	}
}

func TestDiffDocumentsBySection(t *testing.T) {
	a := textDoc("SRS", "SRS", "1 Phạm vi", "x", "2 Yêu cầu", "10%")
	b := textDoc("SRS", "SRS", "1 Phạm vi", "x", "2 Yêu cầu", "15%")
	b.SHA256 = "other"
	d := DiffDocuments([]Document{a}, []Document{b})
	if len(d.Added)+len(d.Removed) != 0 || len(d.Changed) != 1 || d.Changed[0].Section != "2" {
		t.Errorf("%+v", d)
	}
}
