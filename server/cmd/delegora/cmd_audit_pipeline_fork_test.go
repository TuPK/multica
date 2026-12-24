package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

// demoAudit runs the inventory step of an audit of the demo project.
func demoAudit(t *testing.T) (dir, evidence string) {
	t.Helper()
	shop := demoProject(t)
	dir = filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, nil, "init", "--dir", dir, "--repo", "shop="+shop)
	for _, step := range []string{"ingest", "inventory", "diff", "trace"} {
		mustAudit(t, nil, step, "--dir", dir)
	}
	files, err := filepath.Glob(filepath.Join(shop, "*", "evidence", "evidence.yaml"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	return dir, filepath.Dir(files[0])
}

func itemOf(t *testing.T, rep sdlcaudit.ScoreReport, id string) sdlcaudit.ItemResult {
	t.Helper()
	i := slices.IndexFunc(rep.Items, func(i sdlcaudit.ItemResult) bool { return i.ID == id })
	if i < 0 {
		t.Fatalf("the score has no item %s", id)
	}
	return rep.Items[i]
}

func jsonLines(t *testing.T, list ...any) string {
	t.Helper()
	var b strings.Builder
	for _, v := range list {
		raw, err := json.Marshal(v)
		must(t, err)
		b.Write(append(raw, '\n'))
	}
	return batchFile(t, b.String())
}

// formText returns the text of the sheets of a filled form.
func formText(t *testing.T, report, form string) string {
	t.Helper()
	x, err := excelize.OpenFile(filepath.Join(report, "bo-bao-cao", form))
	must(t, err)
	defer x.Close()
	var b strings.Builder
	for _, sheet := range x.GetSheetList() {
		rows, err := x.GetRows(sheet)
		must(t, err)
		for _, r := range rows {
			b.WriteString(strings.Join(r, "\t") + "\n")
		}
	}
	return b.String()
}

func TestAuditPipelineFromEvidenceToReport(t *testing.T) {
	dir, _ := demoAudit(t)
	mustAudit(t, nil, "evidence", "import", "--dir", dir)

	// The project's form says there is no blocker and the scan has one.
	mustAudit(t, nil, "finding", "add", "--dir", dir, "--part", "ops", "--file", jsonLines(t, sdlcaudit.Finding{
		Criterion: "devproc/DEVPROC-007", Kind: "inconsistent", Severity: "high", Statement: "Kết quả quét có 1 lỗi chặn, phiếu khai 0",
		Evidence: []sdlcaudit.Evidence{{Type: "code", Path: ".gitlab-ci.yml", Quote: "stages:"}},
	}))
	var d sdlcaudit.Draft
	mustAudit(t, &d, "checklist", "draft", "devproc", "--dir", dir)
	var fill []any
	for _, q := range d.Open {
		a := sdlcaudit.Answer{Checklist: "devproc", Item: q.Item, Value: "yes", Evidence: []sdlcaudit.Evidence{{Type: "code", Path: ".gitlab-ci.yml", Quote: "stages:"}}}
		if q.Item == "DEVPROC-007" {
			a.Value, a.FindingID = "no", "OPS-001"
		}
		fill = append(fill, a)
	}
	mustAudit(t, nil, "checklist", "fill", "--dir", dir, "--part", "ops", "--file", jsonLines(t, fill...))

	var rep sdlcaudit.ScoreReport
	mustAudit(t, &rep, "score", "--dir", dir)
	if got := itemOf(t, rep, "DEVPROC"); got.Status != sdlcaudit.StatusFail {
		t.Errorf("%+v", got)
	}
	out := filepath.Join(t.TempDir(), "report")
	mustAudit(t, nil, "report", "--dir", dir, "--out", out, "--text", batchFile(t, `{"summary":"Tóm tắt","items":{"DEVPROC":"Số khai lệch với kết quả quét"}}`))
	if got, code, err := runAudit(t, "report", "check", "--dir", dir, "--out", out); err != nil || code != 0 {
		t.Errorf("%d %v %s", code, err, got)
	}
	if text := formText(t, out, "08-van-hanh/quy-trinh-phat-trien.xlsx"); !strings.Contains(text, "OPS-001") {
		t.Errorf("the form does not name the finding:\n%s", text)
	}
}

func TestRefusedEvidenceLeavesTheItemOpen(t *testing.T) {
	dir, _ := demoAudit(t)
	var ev struct{ Refused []struct{ File string } }
	mustAudit(t, &ev, "evidence", "import", "--dir", dir)
	if !slices.ContainsFunc(ev.Refused, func(r struct{ File string }) bool { return strings.Contains(r.File, "pentest") }) {
		t.Errorf("%+v", ev)
	}
	var rep sdlcaudit.ScoreReport
	mustAudit(t, &rep, "score", "--dir", dir)
	if got := itemOf(t, rep, "PENTEST"); got.Status != sdlcaudit.StatusNotAssessed || rep.Verdict == sdlcaudit.VerdictPass {
		t.Errorf("%s %+v", rep.Verdict, got)
	}
}

func TestScreenAndScriptAnswersReachTheForms(t *testing.T) {
	dir, _ := demoAudit(t)
	must(t, os.MkdirAll(filepath.Join(dir, "screens"), 0o755))
	raw, err := json.Marshal(sdlcaudit.ScreenResult{ID: "orders", Title: "Danh sách đơn", Path: "/ui/orders", Main: true, Status: "DONE",
		Shots: []sdlcaudit.Shot{}, Axe: []sdlcaudit.AxeHit{{Rule: "color-contrast", Target: "#create", Summary: "tương phản 2.1"}}})
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "screens", "orders.json"), raw, 0o644))
	script := filepath.Join(t.TempDir(), "orders.jmx")
	must(t, os.WriteFile(script, []byte(`<?xml version="1.0"?><jmeterTestPlan version="1.2"><hashTree><TestPlan testname="p"/><hashTree><ThreadGroup testname="g"><stringProp name="ThreadGroup.num_threads">50</stringProp><stringProp name="ThreadGroup.ramp_time">0</stringProp></ThreadGroup><hashTree><HTTPSamplerProxy testname="Orders"><stringProp name="HTTPSampler.path">/orders</stringProp></HTTPSamplerProxy><hashTree/></hashTree></hashTree></hashTree></jmeterTestPlan>`), 0o644))
	if out, _, err := runAudit(t, "load", "check", script, "--dir", dir); err != nil || !strings.Contains(out, "no_assertion") {
		t.Fatal(out, err)
	}
	out := filepath.Join(t.TempDir(), "report")
	mustAudit(t, nil, "report", "--dir", dir, "--out", out)
	if text := formText(t, out, "07-giao-dien/orders.xlsx"); !strings.Contains(text, "#create") {
		t.Errorf("the measured contrast is not in the interface form:\n%s", text)
	}
	if text := formText(t, out, "06-hieu-nang/ra-soat-kich-ban.xlsx"); !strings.Contains(text, "orders.jmx") {
		t.Errorf("the script check is not in its form:\n%s", text)
	}
}
