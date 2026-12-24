package sdlcaudit

import (
	"slices"
	"testing"
)

func TestFactsFromCoverAndApprovalTable(t *testing.T) {
	d := read(t, wordFile(t, "a.docx", wp("Đặc tả", "Tieu1")+
		wt([]string{"Tên sản phẩm", "Demo Shop"}, []string{"Phiên bản", "1.2.0"}, []string{"Ngày", "03/09/2025"})+
		wt([]string{"Vai trò", "Họ tên", "Ngày"}, []string{"Người soạn", "Trần An", "01/09/2025"}, []string{"Người phê duyệt", "", ""})+
		wp("Lịch sử thay đổi", "Heading2")))
	f := Facts(d)
	if f.Name != "Demo Shop" || f.Version != "1.2.0" || f.Date != "03/09/2025" || !f.HasHistory || f.HasGlossary {
		t.Errorf("%+v", f)
	}
	if len(f.Approvals) != 2 || f.Approved() {
		t.Errorf("approvals %+v", f.Approvals)
	}
	// One person per column, and an English cover without a table.
	f = Facts(read(t, wordFile(t, "b.docx", wt([]string{"Người soạn thảo", "Người phê duyệt"}, []string{"Trần An", "Phạm Chi"}))))
	if !f.Approved() || len(f.Approvals) != 2 {
		t.Errorf("approvals %+v", f.Approvals)
	}
	f = Facts(read(t, textFile(t, "c.md", "Product: Demo Shop\nVersion: 1.0.0\nApproved by: Pham Chi\n")))
	if f.Name != "Demo Shop" || f.Version != "1.0.0" || !f.Approved() {
		t.Errorf("%+v", f)
	}
}

func TestPlaceholdersIgnoreCodeAndHTML(t *testing.T) {
	d := read(t, textFile(t, "a.md", "# A\n<Mô tả chức năng>\n<div class=\"x y\">\nList<String>\n/orders/<id>\n[xem thêm](http://x)\n[Tên khách hàng]\n```\n<not a placeholder>\n```\n<br />\n"))
	var got []string
	for _, h := range Facts(d).Placeholders {
		got = append(got, h.Text)
	}
	if !slices.Equal(got, []string{"<Mô tả chức năng>", "[Tên khách hàng]"}) {
		t.Errorf("%q", got)
	}
}

func TestClassifyReportsMissingAndDuplicates(t *testing.T) {
	types := []DocumentType{
		{ID: "SRS", Match: []string{`(?i)\bsrs\b`}, Required: true, Sections: []string{"Yêu cầu chức năng", "Phạm vi"}},
		{ID: "OA", Match: []string{`(?i)vận hành`}, Required: true},
		{ID: "LLD", Match: []string{`(?i)\blld\b`}},
	}
	docs := []Document{
		{Path: "SRS_v1.docx", Sections: []Section{{ID: "3", Heading: "3 Yêu cầu chức năng"}}},
		{Path: "cu/SRS.docx", Sections: []Section{{ID: "1", Heading: "1. Phạm vi"}, {ID: "2", Heading: "2. Yêu cầu chức năng"}}},
		{Path: "ghi-chu.md", Sections: []Section{{ID: "s1", Heading: "Ghi chú"}}},
	}
	got, r := Classify(docs, types)
	if got[0].Type != "SRS" || !slices.Equal(r.Missing, []string{"OA"}) || len(r.Duplicates["SRS"]) != 2 || !slices.Equal(r.Unclassified, []string{"ghi-chu.md"}) {
		t.Errorf("%+v", r)
	}
	if !slices.Equal(r.MissingSections["SRS_v1.docx"], []string{"Phạm vi"}) || r.MissingSections["cu/SRS.docx"] != nil {
		t.Errorf("sections %+v", r.MissingSections)
	}
}

func TestClassifyNeverCallsAnUnreadableTypeMissing(t *testing.T) {
	_, r := Classify([]Document{read(t, pdfFile(t, "OA.pdf", ""))}, []DocumentType{{ID: "OA", Match: []string{`(?i)\boa\b`}, Required: true}})
	if len(r.Missing) != 0 || !slices.Equal(r.Unreadable, []string{"OA.pdf"}) {
		t.Errorf("%+v", r)
	}
}
