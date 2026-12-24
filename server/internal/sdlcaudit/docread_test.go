package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// wordFile writes a DOCX whose body is the given WordprocessingML.
func wordFile(t *testing.T, name, body string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for part, content := range map[string]string{
		"word/document.xml": `<w:document xmlns:w="` + wordNS + `"><w:body>` + body + `</w:body></w:document>`,
		"word/styles.xml":   `<w:styles xmlns:w="` + wordNS + `"><w:style w:styleId="Tieu1"><w:name w:val="heading 1"/></w:style></w:styles>`,
	} {
		w, err := z.Create(part)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(w, content)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func wp(text, style string) string {
	s := ""
	if style != "" {
		s = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
	}
	return `<w:p>` + s + `<w:r><w:t>` + text + `</w:t></w:r></w:p>`
}

func wt(rows ...[]string) string {
	out := "<w:tbl>"
	for _, r := range rows {
		out += "<w:tr>"
		for _, c := range r {
			out += "<w:tc>" + wp(c, "") + "</w:tc>"
		}
		out += "</w:tr>"
	}
	return out + "</w:tbl>"
}

// pdfFile writes a PDF with one page per string; an empty string is a page without text.
func pdfFile(t *testing.T, name string, pages ...string) string {
	t.Helper()
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"}
	var kids []string
	for _, p := range pages {
		stream := "0 0 m"
		if p != "" {
			stream = "BT /F1 10 Tf 13 TL 50 790 Td\n(" + strings.ReplaceAll(p, "\n", ") Tj T*\n(") + ") Tj\nET"
		}
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", len(objects)))
		kids = append(kids, fmt.Sprintf("%d 0 R", len(objects)))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	var at []int
	for i, o := range objects {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, p := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", p)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func read(t *testing.T, file string) Document {
	t.Helper()
	d, err := ReadDocument(file)
	if err != nil {
		t.Fatal(err)
	}
	d.Path = filepath.Base(d.Path)
	return d
}

func textFile(t *testing.T, name, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestReadDocxHeadingsAndTables(t *testing.T) {
	d := read(t, wordFile(t, "a.docx", wp("1 Giới thiệu", "Tieu1")+wp("Mở đầu", "")+wp("1.1 Phạm vi", "Heading2")+wt([]string{"FR-01", "Login"}, []string{"FR-02", ""})))
	if len(d.Sections) != 2 || d.Sections[0].ID != "1" || d.Sections[1].ID != "1.1" || d.Sections[1].Level != 2 {
		t.Fatalf("%+v", d.Sections)
	}
	if d.Sections[0].Text != "Mở đầu" || d.Sections[1].Text != "FR-01\tLogin\nFR-02" {
		t.Errorf("%+v", d.Sections)
	}
}

func TestReadXlsxSheetPerSection(t *testing.T) {
	file := workbook(t, [][]any{{"Tiêu đề"}, {"a", "b"}}, func(f *excelize.File) {
		_ = f.MergeCell("Sheet1", "A1", "C1")
		_, _ = f.NewSheet("Hai")
		_, _ = f.NewSheet("An")
		_ = f.SetSheetVisible("An", false)
	})
	d := read(t, file)
	if len(d.Sections) != 2 || strings.Count(d.Sections[0].Text, "Tiêu đề") != 1 || d.Sections[1].Heading != "Hai" {
		t.Errorf("%+v", d.Sections)
	}
}

func TestReadPdfWithoutTextIsUnreadable(t *testing.T) {
	d := read(t, pdfFile(t, "scan.pdf", "", ""))
	if d.Unreadable != "no text layer" || len(d.Sections) != 0 {
		t.Errorf("%+v", d)
	}
}

func TestReadPdfListsUnreadablePages(t *testing.T) {
	d := read(t, pdfFile(t, "mixed.pdf", "First page\nVersion: 1.0", "", "Third page"))
	if !slices.Equal(d.UnreadablePages, []int{2}) || len(d.Sections) != 2 || d.Sections[1].ID != "p3" {
		t.Errorf("%+v", d)
	}
}

func TestPdfLibraryReadsWithoutPdftotext(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	d := read(t, pdfFile(t, "a.pdf", "First line\nSecond line"))
	if !strings.Contains(d.Text(), "First line") || !strings.Contains(d.Text(), "Second line") {
		t.Errorf("%+v", d)
	}
}

func TestReadDossierSkipsLockFilesAndFlagsOldFormats(t *testing.T) {
	root := packDir(t, map[string]string{"SRS.md": "# SRS", "~$SRS.docx": "x", ".git/a.md": "x", "old/LLD.doc": "x", "evidence/r.md": "x", "junit.xml": "x"})
	docs, err := ReadDossier(root, filepath.Join(root, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 || docs[0].Path != "SRS.md" || docs[1].Path != "old/LLD.doc" || docs[1].Unreadable == "" {
		t.Errorf("%+v", docs)
	}
}

func TestDocumentsWithDuplicateSectionNumbers(t *testing.T) {
	d := read(t, textFile(t, "a.md", "# 2 A\nx\n# 2 B\ny\n"))
	if d.Sections[0].ID != "2" || d.Sections[1].ID != "2#2" {
		t.Errorf("%+v", d.Sections)
	}
}
