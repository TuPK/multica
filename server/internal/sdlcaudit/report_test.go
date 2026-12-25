package sdlcaudit

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func store(t *testing.T, r *Run, name string, v any) {
	t.Helper()
	if err := writeJSON(r.path(filepath.FromSlash(name)), v); err != nil {
		t.Fatal(err)
	}
}

// reportRun is an audit with a finding, web results, load results and supplied evidence.
func reportRun(t *testing.T) *Run {
	t.Helper()
	r := auditRun(t)
	f := goodFinding()
	f.Statement, f.Recommendation = "API <script>alert(1)</script> chưa có trong tài liệu {{product.name}}", "Bổ sung API vào SRS"
	addFinding(t, r, "code", f)
	store(t, r, "plans/functions.json", MainFunctions{Functions: []MainFunction{{Name: "Đặt hàng", Requirements: []string{"FR-01"}}}})
	store(t, r, "plans/web-cases.json", []WebCase{
		{ID: "TC-01", AutoID: "TC-01", Requirement: "FR-01", Title: "Đăng nhập"}, {ID: "TC-02", AutoID: "TC-02", Requirement: "FR-01", Title: "Sai mật khẩu"},
		{ID: "TC-03", Requirement: "FR-02", Title: "Hủy đơn"},
	})
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store(t, r, "runs/web-1/result.json", RunResult{ID: "web-1", Kind: "web", Status: "DONE", StartedAt: at, EndedAt: at.Add(time.Hour), Cases: []CaseResult{{ID: "TC-01", Status: StatusPass}, {ID: "TC-02", Status: StatusFail, Reason: "sai thông báo"}, {ID: "TC-03", Status: "NOT_RUN", Reason: "chưa có script"}}})
	store(t, r, "runs/load-1/result.json", RunResult{ID: "load-1", Kind: "load", Status: "NOT_RUN", Reason: "chưa được phép bắn tải", StartedAt: at, EndedAt: at})
	store(t, r, "evidence.json", EvidenceReport{Accepted: []EvidenceFile{{File: "pentest.pdf", Kind: "pentest", Weaknesses: []Weakness{{Name: "XSS lưu trữ", Severity: "high", State: "open", Detail: "gửi payload qua ô ghi chú đơn hàng"}}}}})
	return r
}

func writeReport(t *testing.T, r *Run, text ReportText) (string, ReportFiles) {
	t.Helper()
	dir := t.TempDir()
	files, err := r.WriteReport(dir, text)
	if err != nil {
		t.Fatal(err)
	}
	return dir, files
}

func reportFile(t *testing.T, dir, name string) string {
	t.Helper()
	file := filepath.Join(dir, reportFolder, filepath.FromSlash(name))
	if hasExt(name, ".docx", ".xlsx") {
		return read(t, file).Text()
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func checked(t *testing.T, r *Run, dir string) []string {
	t.Helper()
	score, err := r.Score()
	if err != nil {
		t.Fatal(err)
	}
	return CheckReport(dir, score)
}

func TestReportSetIsCompleteAndClean(t *testing.T) {
	r := reportRun(t)
	dir, files := writeReport(t, r, ReportText{})
	if p := checked(t, r, dir); len(p) > 0 {
		t.Error(strings.Join(p, "\n"))
	}
	if len(files.Warnings) > 0 || !slices.Equal(files.Archives, []string{"bo-bao-cao.zip", "bo-bao-cao-attt.zip"}) {
		t.Errorf("%+v %v", files.Warnings, files.Archives)
	}
	for _, name := range []string{conclusionFile, "01-bien-ban-kiem-dinh.docx", "02-phuong-an-kiem-dinh.docx", "03-tham-dinh-ho-so.xlsx", "04-checklist/doi-chieu-ma-nguon.xlsx", "09-phat-hien.xlsx", OutcomeFile, "11-bang-chung/web-1/result.json"} {
		if !slices.Contains(files.Files, name) {
			t.Errorf("no %s", name)
		}
	}
	// Writing again replaces the set instead of mixing two.
	if _, err := r.WriteReport(dir, ReportText{}); err != nil {
		t.Fatal(err)
	}
	if p := checked(t, r, dir); len(p) > 0 {
		t.Error(strings.Join(p, "\n"))
	}
}

func TestReportShowsNotRunPartsWithReason(t *testing.T) {
	dir, _ := writeReport(t, reportRun(t), ReportText{})
	for _, file := range []string{conclusionFile, "01-bien-ban-kiem-dinh.docx"} {
		text := reportFile(t, dir, file)
		for _, want := range []string{"chưa được phép bắn tải", "chưa có script"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not say %q", file, want)
			}
		}
	}
}

func TestReportEscapesProjectText(t *testing.T) {
	dir, _ := writeReport(t, reportRun(t), ReportText{})
	html := reportFile(t, dir, conclusionFile)
	if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Error("project text is not escaped")
	}
	if text := reportFile(t, dir, "09-phat-hien.xlsx"); !strings.Contains(text, "<script>alert(1)</script> chưa có trong tài liệu {{product.name}}") {
		t.Error("the finding does not show its text as written")
	}
}

func TestReportIsSelfContained(t *testing.T) {
	dir, _ := writeReport(t, reportRun(t), ReportText{})
	if m := regexp.MustCompile(`(?i)(src|href)="?(https?:)?//|url\(|@import`).FindString(reportFile(t, dir, conclusionFile)); m != "" {
		t.Errorf("the page loads %q", m)
	}
}

func TestReportTextCannotChangeTheVerdict(t *testing.T) {
	r := reportRun(t)
	dir, files := writeReport(t, r, ReportText{Summary: "KẾT LUẬN: ĐẠT", Conclusion: "Sản phẩm ĐẠT"})
	html := reportFile(t, dir, conclusionFile)
	if files.Verdict != VerdictFail || !strings.Contains(html, `data-verdict="FAIL"`) || !strings.Contains(html, "<strong>KHÔNG ĐẠT") {
		t.Errorf("verdict %s", files.Verdict)
	}
	if !strings.Contains(reportFile(t, dir, "01-bien-ban-kiem-dinh.docx"), "KẾT LUẬN: KHÔNG ĐẠT") {
		t.Error("the minutes show another verdict")
	}
}

func TestUnknownReportTextKeyIsRefused(t *testing.T) {
	if _, err := ParseReportText([]byte(`{"summary":"x","verdict":"PASS"}`)); err == nil || !strings.Contains(err.Error(), "verdict") {
		t.Error(err)
	}
	r := reportRun(t)
	if _, err := r.WriteReport(t.TempDir(), ReportText{Items: map[string]string{"NOPE": "x"}}); err == nil {
		t.Error("a remark on an unknown item was accepted")
	}
}

func TestEveryApplicableItemHasAFile(t *testing.T) {
	r := reportRun(t)
	r.Criteria.Forms = slices.DeleteFunc(r.Criteria.Forms, func(f FormSpec) bool { return f.ID == "srs" || f.ID == "pages" })
	for i := range r.Criteria.Items {
		if r.Criteria.Items[i].ID == "SLA" {
			r.Criteria.Items[i].When = []string{"supplier=external"}
		}
	}
	dir, files := writeReport(t, r, ReportText{})
	var o Outcome
	if err := json.Unmarshal([]byte(reportFile(t, dir, OutcomeFile)), &o); err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{"PENTEST": true, "OS": true, "LEVEL": true} // in the restricted archive
	for _, f := range o.Files {
		for _, id := range f.Items {
			covered[id] = true
		}
	}
	for _, i := range r.Criteria.Items {
		if covered[i.ID] != (i.ID != "SLA") {
			t.Errorf("%s covered: %v", i.ID, covered[i.ID])
		}
	}
	if !slices.Contains(files.Files, "04-checklist/srs-cau-hoi.xlsx") || !strings.Contains(reportFile(t, dir, "04-checklist/srs-cau-hoi.xlsx"), "Chưa xét") {
		t.Error("an item without a form has no list of its open questions")
	}
}

func TestAllFilesShowTheSameNumbers(t *testing.T) {
	r := reportRun(t)
	dir, _ := writeReport(t, r, ReportText{})
	want := "Tổng 3 ca: 1 đạt, 1 không đạt, 0 N/A, 1 chưa chạy"
	for _, file := range []string{"01-bien-ban-kiem-dinh.docx", "05-chuc-nang/ket-qua-chuc-nang.xlsx"} {
		if !strings.Contains(reportFile(t, dir, file), want) {
			t.Errorf("%s does not say %q", file, want)
		}
	}
	if text := reportFile(t, dir, "05-chuc-nang/ket-qua-chuc-nang.xlsx"); !strings.Contains(text, "Đặt hàng\tFR-01\t1\t1\t0\t0\t2\t100\t50\tKhông đạt") {
		t.Error(text)
	}
	var o Outcome
	if err := json.Unmarshal([]byte(reportFile(t, dir, OutcomeFile)), &o); err != nil {
		t.Fatal(err)
	}
	if o.Totals["pass"] != 1 || o.Totals["fail"] != 1 || o.Totals["untested"] != 1 || o.Totals["total"] != 3 {
		t.Error(o.Totals)
	}
	html, minutes := reportFile(t, dir, conclusionFile), reportFile(t, dir, "01-bien-ban-kiem-dinh.docx")
	for _, i := range o.Items {
		if i.Status == StatusNotApplicable {
			continue
		}
		item, _ := r.Criteria.Item(i.ID)
		if !strings.Contains(html, `data-item="`+i.ID+`" data-status="`+i.Status+`"`) || !strings.Contains(minutes, item.Name+"\t"+statusLabels[i.Status]) {
			t.Errorf("%s is not shown as %s everywhere", i.ID, i.Status)
		}
	}
}

func TestMinutesLeaveSignaturesEmpty(t *testing.T) {
	dir, _ := writeReport(t, reportRun(t), ReportText{})
	text := reportFile(t, dir, "01-bien-ban-kiem-dinh.docx")
	_, after, ok := strings.Cut(text, "Người kiểm định\tĐại diện dự án\tNgười phê duyệt")
	if !ok || strings.TrimSpace(after) != "" {
		t.Errorf("%v %q", ok, after)
	}
	if !strings.Contains(reportFile(t, dir, conclusionFile), "Chữ ký") {
		t.Error("the page does not say where a person has to sign")
	}
}

func TestRestrictedDetailStaysOutOfTheMainArchive(t *testing.T) {
	r := reportRun(t)
	f := goodFinding()
	f.Evidence = []Evidence{codeEvidence(3, "app.post('/orders/:id/cancel', cancel)")}
	f.Statement, f.Recommendation, f.Restricted = "Đổi id trên URL là hủy được đơn của người khác", "Kiểm chủ đơn", true
	addFinding(t, r, "code", f)
	dir, files := writeReport(t, r, ReportText{})
	if p := checked(t, r, dir); len(p) > 0 {
		t.Error(strings.Join(p, "\n"))
	}
	all := ""
	for _, name := range files.Files {
		if !strings.HasPrefix(name, evidenceFolder) {
			all += reportFile(t, dir, name)
		}
	}
	for _, secret := range []string{"ô ghi chú đơn hàng", "hủy được đơn của người khác", "/orders/:id/cancel"} {
		if strings.Contains(all, secret) {
			t.Errorf("the main archive says %q", secret)
		}
	}
	if !strings.Contains(all, "XSS lưu trữ") || !strings.Contains(all, "CODE-002") {
		t.Error("the main report hides that the weakness exists")
	}
	zr, err := zip.OpenReader(filepath.Join(dir, "bo-bao-cao-attt.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	secret := read(t, filepath.Join(dir, restrictedFolder, "an-toan-thong-tin.xlsx")).Text()
	if !strings.Contains(secret, "ô ghi chú đơn hàng") || !strings.Contains(secret, "hủy được đơn của người khác") {
		t.Error(secret)
	}
	// An agent that repeats the detail in its text is caught.
	dir, _ = writeReport(t, r, ReportText{Summary: "Đổi id trên URL là hủy được đơn của người khác."})
	if p := checked(t, r, dir); !hasProblem(p, "restricted finding", "CODE-002") {
		t.Error(p)
	}
}

// A case that proves a restricted finding shows how to repeat the attack: its picture, its steps and
// what it saw belong to the restricted archive. That it failed stays in the totals of the main one.
func TestACaseThatProvesARestrictedFindingStaysOut(t *testing.T) {
	r := reportRun(t)
	picture := "files-read/TC-02/test-failed-1.png"
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store(t, r, "runs/web-1/result.json", RunResult{ID: "web-1", Kind: "web", Status: "DONE", StartedAt: at, EndedAt: at, Cases: []CaseResult{
		{ID: "TC-01", Status: StatusFail, Reason: "sai tiêu đề"}, {ID: "TC-02", Status: StatusFail, Reason: "khách mở được trang quản trị", Files: []string{picture}}}})
	store(t, r, "runs/web-1/spec.json", map[string]string{"plan": "khách mở trang quản trị"})
	store(t, r, "runs/web-1/"+picture, "picture")
	proof := func(id string) Evidence { return Evidence{Type: "run", RunID: "web-1", CaseID: id} }
	hidden := goodFinding()
	hidden.Statement, hidden.Restricted = "Khách mở được trang quản trị bằng địa chỉ trực tiếp", true
	hidden.Evidence = []Evidence{{Type: "run", RunID: "web-1", CaseID: "TC-02", Path: picture}}
	addFinding(t, r, "code", hidden)
	open := goodFinding()
	open.Statement, open.Evidence = "Bảng tổng hợp ghi mọi ca đều đạt", []Evidence{proof("TC-01"), proof("TC-02")}
	addFinding(t, r, "test", open)

	dir, files := writeReport(t, r, ReportText{})
	if p := checked(t, r, dir); len(p) > 0 {
		t.Error(strings.Join(p, "\n"))
	}
	at1 := evidenceFolder + "/web-1/"
	for _, name := range []string{at1 + picture, at1 + "spec.json", at1 + "result.json"} {
		if !slices.Contains(files.Restricted, name) {
			t.Errorf("the restricted archive lacks %s", name)
		}
	}
	if slices.Contains(files.Files, at1+picture) || slices.Contains(files.Files, at1+"spec.json") {
		t.Errorf("the main archive holds the proof: %v", files.Files)
	}
	for _, name := range files.Files {
		if body := reportFile(t, dir, name); strings.Contains(body, "trang quản trị") || strings.Contains(body, "Sai mật khẩu") {
			t.Errorf("%s tells what case TC-02 does", name)
		}
	}
	var run RunResult
	if err := json.Unmarshal([]byte(reportFile(t, dir, at1+"result.json")), &run); err != nil {
		t.Fatal(err)
	}
	if run.Cases[0].Reason != "sai tiêu đề" || run.Cases[1].Status != StatusFail || run.Cases[1].Reason != restrictedNote || len(run.Cases[1].Files) > 0 {
		t.Errorf("cases = %+v", run.Cases)
	}
	o, err := readOutcome(filepath.Join(dir, reportFolder, OutcomeFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range o.Findings {
		if slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.CaseID == "TC-02" }) {
			t.Errorf("%s still points to TC-02", f.ID)
		}
	}
	// The check sees it when an open finding points there after all.
	for i := range o.Findings {
		o.Findings[i].Evidence = append(o.Findings[i].Evidence, proof("TC-02"))
	}
	raw, err := marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, reportFolder, OutcomeFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if p := checked(t, r, dir); !hasProblem(p, "TC-02", "restricted finding") {
		t.Error(p)
	}
}

// A form shows only the verdict, so the verdict itself says that it is not final.
func TestAProvisionalVerdictSaysSoEverywhere(t *testing.T) {
	r := reportRun(t)
	if !r.State.Provisional {
		t.Fatal("the audit has its own criteria")
	}
	score, err := r.Score()
	if err != nil {
		t.Fatal(err)
	}
	data, err := r.FormData(score, ReportText{})
	if err != nil {
		t.Fatal(err)
	}
	if v := data["verdict"].(string); !strings.HasSuffix(v, " (tạm tính)") {
		t.Errorf("verdict = %q", v)
	}
	dir, _ := writeReport(t, r, ReportText{})
	if page := reportFile(t, dir, conclusionFile); strings.Contains(page, "(tạm tính) (tạm tính)") || !strings.Contains(page, "(tạm tính)") {
		t.Error("the first page repeats the mark or lacks it")
	}
}

func TestAQuoteSharedWithAnOpenFindingIsNoLeak(t *testing.T) {
	r := reportRun(t)
	hidden, open := goodFinding(), goodFinding()
	hidden.Evidence = []Evidence{codeEvidence(3, "app.post('/orders/:id/cancel', cancel)")}
	hidden.Statement, hidden.Restricted = "Đổi id trên URL là hủy được đơn của người khác", true
	open.Evidence, open.Statement = hidden.Evidence, "API hủy đơn chưa có trong đặc tả"
	addFinding(t, r, "code", hidden)
	addFinding(t, r, "code", open)
	dir, _ := writeReport(t, r, ReportText{})
	if p := checked(t, r, dir); len(p) > 0 {
		t.Error(strings.Join(p, "\n"))
	}
}

func TestReportCheckFindsEachDefect(t *testing.T) {
	r := reportRun(t)
	path := func(dir, name string) string { return filepath.Join(dir, reportFolder, filepath.FromSlash(name)) }
	put := func(file, content string) {
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		damage func(dir string)
		want   []string
	}{
		"missing file":    {func(dir string) { _ = os.Remove(path(dir, "09-phat-hien.xlsx")) }, []string{"09-phat-hien.xlsx is missing"}},
		"changed file":    {func(dir string) { put(path(dir, conclusionFile), "ĐẠT") }, []string{conclusionFile, "changed after"}},
		"unreadable file": {func(dir string) { put(path(dir, "03-tham-dinh-ho-so.xlsx"), "x") }, []string{"03-tham-dinh-ho-so.xlsx cannot be opened"}},
		"extra file":      {func(dir string) { put(path(dir, "ghi-chu.txt"), "x") }, []string{"ghi-chu.txt does not belong"}},
		"secret":          {func(dir string) { put(path(dir, conclusionFile), "db_password: Sup3rSecret99") }, []string{conclusionFile, "secret"}},
		"left-over mark": {func(dir string) {
			raw := docx(t, wp("{{verdict}}", ""), nil)
			put(path(dir, "01-bien-ban-kiem-dinh.docx"), string(raw))
		}, []string{"01-bien-ban-kiem-dinh.docx still holds the mark {{verdict}}"}},
		"other result": {func(dir string) {
			raw, _ := os.ReadFile(path(dir, OutcomeFile))
			put(path(dir, OutcomeFile), strings.Replace(string(raw), `"verdict": "FAIL"`, `"verdict": "PASS"`, 1))
		}, []string{"the report says PASS and the score says FAIL"}},
		"answer without a place": {func(dir string) {
			o, _ := readOutcome(path(dir, OutcomeFile))
			o.Answers = append(o.Answers, Answer{Checklist: "srs", Item: "X", Value: "yes", By: "agent"})
			if err := writeJSON(path(dir, OutcomeFile), o); err != nil {
				t.Fatal(err)
			}
		}, []string{"srs/X", "without a place"}},
	} {
		dir, _ := writeReport(t, r, ReportText{})
		c.damage(dir)
		if p := checked(t, r, dir); !hasProblem(p, c.want...) {
			t.Errorf("%s: %v", name, p)
		}
	}
}

func TestTwoCriteriaPacksOneCode(t *testing.T) {
	r := reportRun(t)
	first, _ := writeReport(t, r, ReportText{})
	r.Criteria.Dir = packDir(t, map[string]string{
		"templates/minutes.docx": string(docx(t, wp("Biên bản {{product.name}}: {{verdict}}", "")+wt([]string{"SRS", "{{has doc:SRS}}", "{{result item:SRS}}", "{{note item:SRS}}"}), nil)),
	})
	r.Criteria.Forms[0].File = "templates/minutes.docx"
	second, files := writeReport(t, r, ReportText{})
	if len(files.Warnings) > 0 {
		t.Error(files.Warnings)
	}
	a, b := reportFile(t, first, "01-bien-ban-kiem-dinh.docx"), reportFile(t, second, "01-bien-ban-kiem-dinh.docx")
	if a == b || !strings.Contains(b, "Biên bản Demo Shop: KHÔNG ĐẠT") || !strings.Contains(b, "SRS\tCó\t") {
		t.Error(b)
	}
	// No item may vanish because the organisation's minutes have no row for it.
	_, appendix, ok := strings.Cut(b, "Phụ lục")
	if !ok || !strings.Contains(appendix, "Mã nguồn so với tài liệu\tKhông đạt") || strings.Contains(appendix, "Đặc tả yêu cầu\t") {
		t.Error(appendix)
	}
	if p := checked(t, r, second); len(p) > 0 {
		t.Error(p)
	}
}

func TestBrokenTemplateFallsBackAndIsReported(t *testing.T) {
	r := reportRun(t)
	r.Criteria.Dir = packDir(t, map[string]string{"bad.docx": "nope", "marks.xlsx": string(formBytes(t, [][]any{{"{{no.such}}"}}, nil))})
	r.Criteria.Forms[0].File, r.Criteria.Forms[1].File = "bad.docx", "gone.docx"
	r.Criteria.Forms[2].File = "marks.xlsx"
	dir, files := writeReport(t, r, ReportText{})
	if len(files.Warnings) != 3 || files.Warnings[1].Form != "plan" || !strings.Contains(files.Warnings[2].Message, "no.such") {
		t.Errorf("%+v", files.Warnings)
	}
	if !strings.Contains(reportFile(t, dir, conclusionFile), "gone.docx") || !strings.Contains(reportFile(t, dir, "01-bien-ban-kiem-dinh.docx"), "KHÔNG ĐẠT") {
		t.Error("the fallback is not used or not reported")
	}
	if p := checked(t, r, dir); len(p) > 0 {
		t.Error(p)
	}
}

func TestCheckFormsNamesEachProblem(t *testing.T) {
	c, err := LoadCriteria("")
	if err != nil {
		t.Fatal(err)
	}
	if p := CheckForms(c, ""); len(p) > 0 {
		t.Error("the default forms: ", p)
	}
	dir := packDir(t, map[string]string{"a.xlsx": string(formBytes(t, [][]any{{"{{product.nam}}"}}, nil)), "b.docx": string(docx(t, wp("{{#documents}}{{.nope}}", ""), nil)), "c.docx": string(docx(t, wp("{{restricted.weaknesses}}", ""), nil))})
	c.Forms = []FormSpec{{ID: "A", Kind: "xlsx", File: "a.xlsx"}, {ID: "B", Kind: "docx", File: "b.docx"}, {ID: "C", Kind: "docx", File: "c.docx"}, {ID: "D", Kind: "docx", File: "d.docx"}}
	p := CheckForms(c, dir)
	for _, want := range [][]string{{"form A", "product.nam"}, {"form B", "nope"}, {"form C", "restricted"}, {"form D", "no such file"}} {
		if !hasProblem(p, want...) {
			t.Errorf("%v not in %v", want, p)
		}
	}
}

func TestPriorIssueWithoutACaseIsAFinding(t *testing.T) {
	r := reportRun(t)
	store(t, r, "state.json", r.State)
	r.State.Sources[0].BaselineSHA = "b"
	if err := os.MkdirAll(r.path("inputs", "prior-issues"), 0o755); err != nil {
		t.Fatal(err)
	}
	table := "# Tồn tại\n| Mã | Nội dung | Ca kiểm thử |\n|---|---|---|\n| LOI-1 | Đăng nhập chậm | TC-01 |\n| LOI-2 | Thông báo sai | TC-02 |\n| LOI-3 | Mất đơn hàng | |\n"
	if err := os.WriteFile(r.path("inputs", "prior-issues", "cu.md"), []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, _ := writeReport(t, r, ReportText{})
	found := reportFile(t, dir, "09-phat-hien.xlsx")
	if strings.Contains(found, "PRIOR-LOI-1") || !strings.Contains(found, "PRIOR-LOI-2") || !strings.Contains(found, "PRIOR-LOI-3") {
		t.Error(found)
	}
	if text := reportFile(t, dir, "05-chuc-nang/ket-qua-chuc-nang.xlsx"); !strings.Contains(text, "LOI-1\tĐăng nhập chậm\tTC-01\tĐã khắc phục") {
		t.Error(text)
	}
}

func TestEvidenceZipLeavesOutExcludedFiles(t *testing.T) {
	r := reportRun(t)
	for _, name := range []string{"a.png", "b.png", "samples.jtl", "tool.log"} {
		if err := os.WriteFile(r.path("runs", "web-1", name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store(t, r, "runs/web-1/excluded.json", []Exclusion{{File: "b.png", Reason: "có dữ liệu cá nhân"}})
	_, files := writeReport(t, r, ReportText{})
	var got []string
	for _, f := range files.Files {
		if strings.HasPrefix(f, evidenceFolder+"/web-1/") {
			got = append(got, filepath.Base(f))
		}
	}
	if !slices.Equal(got, []string{"a.png", "result.json"}) {
		t.Error(got)
	}
}

func TestEvidenceZipSplitsAt95MiB(t *testing.T) {
	old := maxArchiveBytes
	defer func() { maxArchiveBytes = old }()
	r := reportRun(t)
	for _, name := range []string{"a.png", "b.png"} {
		if err := os.WriteFile(r.path("runs", "web-1", name), make([]byte, 600<<10), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	maxArchiveBytes = 1 << 20
	_, files := writeReport(t, r, ReportText{})
	if !slices.Equal(files.Archives, []string{"bo-bao-cao.zip", "bo-bao-cao-bang-chung-1.zip", "bo-bao-cao-bang-chung-2.zip", "bo-bao-cao-attt.zip"}) {
		t.Error(files.Archives)
	}
}

func TestUpdatesNeedAKnownSection(t *testing.T) {
	r := reportRun(t)
	u := DocUpdate{DocumentType: "SRS", Section: "Yêu cầu chức năng", Change: "add", Text: "FR-03 Xem đơn", FindingIDs: []string{"CODE-001"}}
	dir, _ := writeReport(t, r, ReportText{Updates: []DocUpdate{u}})
	if text := reportFile(t, dir, "10-de-xuat-cap-nhat/srs.md"); !strings.Contains(text, "## Yêu cầu chức năng") || !strings.Contains(text, "FR-03 Xem đơn") {
		t.Error(text)
	}
	for want, change := range map[string]func(*DocUpdate){
		"no section": func(u *DocUpdate) { u.Section = "Giá vốn" }, "document type": func(u *DocUpdate) { u.DocumentType = "XYZ" },
		"no finding": func(u *DocUpdate) { u.FindingIDs = []string{"CODE-9"} }, "change": func(u *DocUpdate) { u.Change = "delete" },
	} {
		bad := u
		change(&bad)
		if _, err := r.WriteReport(t.TempDir(), ReportText{Updates: []DocUpdate{bad}}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestReauditMarksFindingsFixedOpenOrNew(t *testing.T) {
	r := reportRun(t)
	gone := goodFinding()
	gone.Evidence = []Evidence{codeEvidence(1, "// shop")}
	gone.Statement = "Chú thích sai"
	kept := goodFinding()
	kept.Criterion, kept.Statement = "COD-1", "Lỗi vẫn còn nguyên"
	kept.Evidence = []Evidence{codeEvidence(3, "app.post('/orders/:id/cancel', cancel)")}
	unknown := Finding{ID: "DOCS-9", Criterion: "DOC-2", Kind: "missing", Severity: "low", Statement: "Thiếu mục phạm vi"}
	first := addFinding(t, r, "code", gone)
	second := addFinding(t, r, "code", kept)
	dir, _ := writeReport(t, r, ReportText{})
	before, err := readOutcome(filepath.Join(dir, reportFolder, OutcomeFile))
	if err != nil {
		t.Fatal(err)
	}
	before.Findings = append(before.Findings, unknown)
	// The comment the first finding quoted is not in the source any more; the second line still is.
	for i := range before.Findings {
		if before.Findings[i].ID == first.ID {
			before.Findings[i].Evidence[0].Quote = "// shop, giá chưa giảm"
		}
	}
	store(t, r, "inputs/previous/"+OutcomeFile, before)
	for _, id := range []string{first.ID, second.ID} {
		if _, err := r.ReviseFinding("code", Finding{ID: id, Status: "withdrawn", Note: "không ghi lại"}); err != nil {
			t.Fatal(err)
		}
	}
	fresh := goodFinding()
	fresh.Evidence = []Evidence{{Type: "document", Document: "SRS.md", Quote: "Người phê duyệt: Trần B"}}
	fresh.Severity = "low"
	addFinding(t, r, "code", fresh)
	dir, _ = writeReport(t, r, ReportText{})
	text := reportFile(t, dir, "09-phat-hien.xlsx")
	for _, want := range []string{`CODE-001\t.*\tCòn tồn tại`, `CODE-004\t.*\tMới`, `CODE-002\tCao\tChú thích sai\tĐã khắc phục`,
		`CODE-003\tCao\tLỗi vẫn còn nguyên\tChưa xác nhận đã sửa`, `DOCS-9\tThấp\tThiếu mục phạm vi\tChưa kiểm lại`} {
		if !regexp.MustCompile(want).MatchString(text) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestAutomationFourRatios(t *testing.T) {
	f := MainFunctions{Functions: []MainFunction{{Name: "A"}, {Name: "B"}, {Name: "C"}, {Name: "D", NotAutomatable: "CAPTCHA"}}}
	c := func(id, auto, fn string) WebCase { return WebCase{ID: id, AutoID: auto, Functions: []string{fn}} }
	manual := c("9", "", "D")
	manual.NotAutomatable = "CAPTCHA"
	cases := []WebCase{c("1", "1", "A"), c("2", "2", "A"), c("3", "3", "B"), c("4", "4", "B"), c("5", "", "B"), c("6", "", "C"), manual, c("10", "10", "none")}
	got := Automation(f, cases, []CaseResult{{ID: "1", Status: StatusPass}, {ID: "2", Status: StatusPass}, {ID: "3", Status: StatusPass}, {ID: "4", Status: "FLAKY"}, {ID: "10", Status: StatusPass}})
	for name, r := range map[string][3]int{"flow coverage": {got.FlowCoverage.Num, got.FlowCoverage.Den, 203}, "case coverage": {got.CaseCoverage.Num, got.CaseCoverage.Den, 406}, "flow pass": {got.FlowPass.Num, got.FlowPass.Den, 102}, "case pass": {got.CasePass.Num, got.CasePass.Den, 304}} {
		if r[0]*100+r[1] != r[2] {
			t.Errorf("%s is %d/%d", name, r[0], r[1])
		}
	}
	if !got.Provisional || !slices.Equal(got.Unexplained, []string{"5", "6"}) {
		t.Errorf("%+v", got)
	}
	if none := Automation(MainFunctions{}, nil, nil); none.FlowPass.Pct != nil {
		t.Error("nothing measured is a percentage")
	}
}
