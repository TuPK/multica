package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func docx(t *testing.T, body string, more map[string]string) []byte {
	t.Helper()
	parts := map[string]string{"word/document.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" + `<w:document xmlns:w="` + wordNS + `" xmlns:mc="urn:mc"><w:body>` + body + `</w:body></w:document>`, "word/styles.xml": "<styles/>"}
	for k, v := range more {
		parts[k] = v
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func part(t *testing.T, raw []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	b, ok := zipPart(zr, name)
	if !ok {
		t.Fatalf("no part %s", name)
	}
	return string(b)
}

func fillWord(t *testing.T, body string, more map[string]string) []byte {
	t.Helper()
	out, _, err := FillDOCX(docx(t, body, more), shopData)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wordLines(t *testing.T, raw []byte) string {
	t.Helper()
	var d Document
	if err := readDOCX(raw, &d); err != nil {
		t.Fatal(err)
	}
	return d.Text()
}

func TestDOCXMarkSplitAcrossRuns(t *testing.T) {
	out := fillWord(t, `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Tên: {{prod</w:t></w:r><w:proofErr w:type="spellStart"/><w:r><w:t>uct.na</w:t></w:r><w:r><w:t>me}} bản {{product.version}}.</w:t></w:r></w:p>`, nil)
	doc := part(t, out, "word/document.xml")
	if !strings.Contains(doc, `<w:b/></w:rPr><w:t xml:space="preserve">Tên: Demo Shop</w:t>`) || !strings.Contains(doc, `<w:t xml:space="preserve"> bản 1.1.0.</w:t>`) || !strings.Contains(doc, "proofErr") {
		t.Error(doc)
	}
}

func TestDOCXRepeatedRowInsideTable(t *testing.T) {
	out := fillWord(t, wt([]string{"Tên", "Đạt"}, []string{"{{#functions}}{{.name}}", "{{.pass}} {{result .status}}"}, []string{"Cộng", "{{product.name}}"})+wp("{{#items}}{{.id}}: {{.note}}", ""), nil)
	got := wordLines(t, out)
	for _, want := range []string{"Tìm kiếm\t3 Đạt", "=1+1\t2 Không đạt", "{{product.name}}\t1.5 Đạt", "Cộng\tDemo Shop", "SRS: DOCS-001", "URD: —"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Count(part(t, out, "word/document.xml"), "<w:tr>") != 5 {
		t.Error("the table has the wrong number of rows")
	}
}

func TestDOCXEmptyListLeavesOneRow(t *testing.T) {
	got := wordLines(t, fillWord(t, wt([]string{"Tên"}, []string{"{{#empty}}{{.a}}", "{{.b}}"}, []string{"cuối"}), nil))
	if !strings.Contains(got, "Tên\n"+emptyList) || !strings.Contains(got, "cuối") || strings.Contains(got, "{{") {
		t.Error(got)
	}
}

func TestDOCXMarksInHeaderFooterNestedTableTextBoxAndControl(t *testing.T) {
	head := func(text string) string {
		return `<w:hdr xmlns:w="` + wordNS + `">` + wp(text, "") + `</w:hdr>`
	}
	nested := `<w:tbl><w:tr><w:tc>` + wt([]string{"{{#functions}}{{.name}}"}) + wp("{{product.version}}", "") + `</w:tc></w:tr></w:tbl>`
	box := `<w:p><w:r><mc:AlternateContent><mc:Choice><w:txbxContent>` + wp("hộp {{product.name}}", "") + `</w:txbxContent></mc:Choice></mc:AlternateContent></w:r><w:r><w:t>ngoài {{product.version}}</w:t></w:r></w:p>`
	control := `<w:sdt><w:sdtPr><w:showingPlcHdr/><w:tag w:val="t"/></w:sdtPr><w:sdtContent>` + wp("{{product.name}}", "") + `</w:sdtContent></w:sdt>`
	out := fillWord(t, nested+box+control, map[string]string{"word/header1.xml": head("đầu {{product.name}}"), "word/footer2.xml": head("chân {{product.version}}")})
	doc := part(t, out, "word/document.xml")
	if strings.Contains(doc, "{{#") || strings.Contains(doc, "{{.") || strings.Contains(doc, "showingPlcHdr") || !strings.Contains(doc, `<w:tag w:val="t"/>`) || !strings.Contains(doc, "hộp Demo Shop") || !strings.Contains(doc, "ngoài 1.1.0") || strings.Count(doc, "<w:tr>") != 4 {
		t.Error(doc)
	}
	if !strings.Contains(part(t, out, "word/header1.xml"), "đầu Demo Shop") || !strings.Contains(part(t, out, "word/footer2.xml"), "chân 1.1.0") {
		t.Error("the header or footer is not filled")
	}
}

func TestDOCXUntouchedPartsAreByteEqual(t *testing.T) {
	keep := `<w:p w:rsidR="00A1"><w:r><w:t>giữ  nguyên &amp; &#x2014;</w:t></w:r></w:p><!-- note --><w:p/>`
	raw := docx(t, keep, map[string]string{"word/media/a.bin": "\x00\x01"})
	out, _, err := FillDOCX(raw, shopData)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"word/document.xml", "word/styles.xml", "word/media/a.bin"} {
		if part(t, raw, name) != part(t, out, name) {
			t.Errorf("%s changed", name)
		}
	}
	filled := part(t, fillWord(t, keep+wp("{{product.name}}", ""), nil), "word/document.xml")
	if !strings.Contains(filled, keep) {
		t.Error("filling one paragraph changed another")
	}
}

func TestDOCXProjectTextIsNeverMarkup(t *testing.T) {
	d := FormData{"text": FormData{"a": "<w:br/> & \"x\" {{product.name}} \x07dòng 1\ndòng 2"}}
	out, _, err := FillDOCX(docx(t, wp("{{text a}}", ""), nil), d)
	if err != nil {
		t.Fatal(err)
	}
	doc := part(t, out, "word/document.xml")
	if !strings.Contains(doc, "&lt;w:br/&gt; &amp;") || !strings.Contains(doc, "{{product.name}} dòng 1</w:t><w:br/><w:t") {
		t.Error(doc)
	}
	if _, err := parseXML([]byte(doc)); err != nil {
		t.Error(err)
	}
}

func TestDOCXUnknownMarkNamesItsParagraph(t *testing.T) {
	_, _, err := FillDOCX(docx(t, wp("Khách: {{customer.name}}", ""), nil), shopData)
	if err == nil || !strings.Contains(err.Error(), "Khách") || !strings.Contains(err.Error(), "customer.name") {
		t.Error(err)
	}
	if _, _, err := FillDOCX([]byte("nope"), shopData); err == nil {
		t.Error("a broken file was filled")
	}
}

func TestScanDOCX(t *testing.T) {
	s, err := ScanForm(docx(t, wp("{{product.name}}", ""), map[string]string{"word/header1.xml": `<w:hdr xmlns:w="` + wordNS + `">` + wp("{{run.id}}", "") + `</w:hdr>`}))
	if err != nil || s.Kind != "docx" || len(s.Marks) != 2 {
		t.Errorf("%+v %v", s, err)
	}
}
