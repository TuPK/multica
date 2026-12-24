package sdlcaudit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// supplied is an audit of version 1.5.0 on 2026-12-01 with files from the project.
func supplied(t *testing.T, files map[string]string) (*Run, EvidenceReport) {
	t.Helper()
	r := emptyRun(t)
	r.State.Date, r.State.TargetVersion = "2026-12-01", "1.5.0"
	r.State.Profile.Product = Product{Name: "Demo Shop", System: "shop-main"}
	return r, importEvidence(t, r, packDir(t, files))
}

func importEvidence(t *testing.T, r *Run, dir string) EvidenceReport {
	t.Helper()
	rep, err := r.ImportEvidence(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func metricsOf(t *testing.T, r *Run) map[string]float64 {
	t.Helper()
	list, err := r.Metrics()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, m := range list {
		out[strings.TrimSpace(m.Name+" "+m.Subject)] = m.Value
	}
	return out
}

const pentest = "# Kết quả\n\nTổng số lỗ hổng còn mở: 0, đã đóng 1.250.\n"

func manifest(fields string) string {
	return "version: 1\nfiles:\n  - { file: p.md, kind: pentest, " + fields + ` metrics: { pentest.open: 0 }, quotes: { pentest.open: "lỗ hổng còn mở: 0" } }` + "\n"
}

func TestEvidenceRefusalTable(t *testing.T) {
	const good = "system: shop-main, version: 1.4.2, date: 2026-11-20,"
	for want, files := range map[string]map[string]string{
		"":             {"p.md": pentest, "evidence.yaml": manifest(good)},
		refusedSystem:  {"p.md": pentest, "evidence.yaml": manifest("system: other,")},
		refusedMajor:   {"p.md": pentest, "evidence.yaml": manifest(`version: "0.9",`)},
		refusedOld:     {"p.md": pentest, "evidence.yaml": manifest("date: 2026-08-01,")},
		refusedText:    {"evidence.yaml": manifest(good)},
		refusedUnknown: {"p.md": pentest},
	} {
		r, rep := supplied(t, files)
		if want == "" {
			if len(rep.Refused) > 0 || len(rep.Accepted) != 1 || rep.Metrics != 1 || !slices.Equal(rep.Accepted[0].Items, []string{"PENTEST"}) {
				t.Errorf("good file: %+v", rep)
			}
			continue
		}
		if len(rep.Refused) != 1 || rep.Refused[0] != (RefusedEvidence{"p.md", want}) || len(rep.Accepted) > 0 || len(metricsOf(t, r)) > 0 {
			t.Errorf("%s: %+v", want, rep)
		}
	}
	_, rep := supplied(t, map[string]string{"sonar.json": `{"component":{"measures":[`})
	if len(rep.Refused) != 1 || rep.Refused[0].Reason != refusedText {
		t.Errorf("a broken file: %+v", rep)
	}
}

func TestEvidenceDefaultsToTheRunSystemAndIsAnAssumption(t *testing.T) {
	_, rep := supplied(t, map[string]string{"p.md": pentest, "evidence.yaml": manifest("")})
	if len(rep.Accepted) != 1 || rep.Accepted[0].System != "shop-main" || len(rep.Assumptions) != 3 || !strings.Contains(rep.Assumptions[0], "shop-main") {
		t.Errorf("%+v", rep)
	}
}

func TestDeclaredMetricMustBeQuotedFromTheFile(t *testing.T) {
	for quote, want := range map[string]string{
		"lỗ hổng còn mở: 0": "", "đã đóng 1.250": "không nêu số 0", "Không còn lỗ hổng": "không có trong tệp", "": "không có câu trích dẫn",
	} {
		text := strings.Replace(manifest(""), "lỗ hổng còn mở: 0", quote, 1)
		r, rep := supplied(t, map[string]string{"p.md": pentest, "evidence.yaml": text})
		if want == "" {
			if len(rep.Mismatches) > 0 || len(metricsOf(t, r)) != 1 {
				t.Errorf("%q: %+v", quote, rep)
			}
			continue
		}
		if len(rep.Mismatches) != 1 || !strings.Contains(rep.Mismatches[0].Reason, want) || rep.Mismatches[0].File != "p.md" || len(metricsOf(t, r)) > 0 {
			t.Errorf("%q: %+v", quote, rep.Mismatches)
		}
	}
	for text, v := range map[string]float64{"còn 1.250 lỗi": 1250, "đạt 99,5%": 99.5, "is 99.5 %": 99.5, "Phục hồi thành công": 1, "Không có lỗi": 0} {
		if !states(text, v) {
			t.Errorf("%q does not state %v", text, v)
		}
	}
	for text, v := range map[string]float64{"Không thành công": 1, "Có lỗi": 0, "12 lỗi": 2, "Nhiều lỗi": 7} {
		if states(text, v) {
			t.Errorf("%q states %v", text, v)
		}
	}
}

const sonarFile = `{"component":{"key":"shop","version":"1.5.0","measures":[{"metric":"sqale_index","value":"480"},{"metric":"security_rating","value":"2.0"},{"metric":"alert_status","value":"ERROR"},{"metric":"blocker_violations","value":"%s"},{"metric":"ncloc","value":"9"}]}}`

func TestSonarMeasuresAreMapped(t *testing.T) {
	r, rep := supplied(t, map[string]string{"scan.json": fmt.Sprintf(sonarFile, "1"),
		"evidence.yaml": "version: 1\nfiles: [{ file: scan.json, kind: code_quality, metrics: { quality.blocker: 0 } }]"})
	want := map[string]float64{"quality.debt_days shop": 1, "quality.security_rating shop": 2, "quality.gate_passed shop": 0, "quality.blocker shop": 1}
	if got := metricsOf(t, r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v", got)
	}
	if len(rep.Mismatches) != 1 || rep.Mismatches[0].Reason != "tệp ghi 1" || !slices.Equal(rep.Accepted[0].Items, []string{"DEVPROC"}) {
		t.Errorf("%+v", rep)
	}
}

func TestSarifCountsUnjustifiedSuppressions(t *testing.T) {
	const text = `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"scan","rules":[{"id":"a","properties":{"security-severity":"9.1"}},{"id":"b","defaultConfiguration":{"level":"error"}}]}},"results":[
{"ruleId":"a"},{"ruleId":"a","suppressions":[{"kind":"external"}]},{"ruleId":"a","suppressions":[{"kind":"external","justification":"not reachable"}]},{"ruleId":"a","suppressions":[{"status":"rejected","justification":"no"}]},
{"ruleId":"b"},{"ruleId":"c"},{"ruleId":"c","level":"note"},{"ruleId":"c","level":"none"},{"ruleId":"a","kind":"pass"},{"ruleId":"a","baselineState":"absent"},{"ruleId":"c","properties":{"security-severity":7.5}}]}]}`
	r, _ := supplied(t, map[string]string{"s.sarif": text})
	want := map[string]float64{"security_scan.critical scan": 3, "security_scan.high scan": 2, "security_scan.medium scan": 1, "security_scan.low scan": 1}
	if got := metricsOf(t, r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v", got)
	}
}

const series = `time,subject,metric,value
2026-12-01T09:59:00Z,app-1,cpu_pct,99
2026-12-01T10:00:00Z,app-1,cpu_pct,40
2026-12-01T10:05:00Z,app-1,cpu_pct,60
2026-12-01T10:06:00Z,app-1,cpu_pct,n/a
2026-12-01T03:00:00Z,mail,alert.delay_min,4
`

func loadedAt(t *testing.T, r *Run, from, to string) {
	t.Helper()
	res := RunResult{ID: "load-1", Kind: "load", Status: RunDone, StartedAt: at(t, from), EndedAt: at(t, to), Transactions: []TransactionResult{{Name: "a", Samples: 1}}}
	if err := writeJSON(r.path("runs", "load-1", runFile), res); err != nil {
		t.Fatal(err)
	}
}

func TestSeriesPeakInsideTheRunWindow(t *testing.T) {
	dir := packDir(t, map[string]string{"m.csv": series})
	r, _ := supplied(t, nil)
	loadedAt(t, r, "2026-12-01T10:00:00Z", "2026-12-01T10:10:00Z")
	importEvidence(t, r, dir)
	want := map[string]float64{"server.cpu_avg app-1": 50, "server.cpu_max app-1": 60, "alert.delay_min_avg mail": 4, "alert.delay_min_max mail": 4}
	if got := metricsOf(t, r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v", got)
	}
	loadedAt(t, r, "2026-12-01T20:00:00Z", "2026-12-01T20:10:00Z")
	rep := importEvidence(t, r, dir)
	if got := metricsOf(t, r); len(got) != 2 || !slices.ContainsFunc(rep.Mismatches, func(m Mismatch) bool { return strings.Contains(m.Reason, "khung giờ") }) {
		t.Errorf("%v %+v", got, rep)
	}
}

func TestSeriesUsesTheTimeOfASuppliedLoadTest(t *testing.T) {
	start := at(t, "2026-12-01T10:00:00Z").UnixMilli()
	files := map[string]string{"a.csv": series, "b.jtl": jtlHead + jtlRow(int(start), 5, "List", "200", "OK", true, 1) + jtlRow(int(start)+6*60000, 5, "List", "200", "OK", true, 1)}
	r, rep := supplied(t, files)
	if got := metricsOf(t, r); got["server.cpu_max app-1"] != 60 {
		t.Errorf("%v %+v", got, rep)
	}
	importEvidence(t, r, packDir(t, files))
	if runs, err := r.runResults(); err != nil || len(runs) != 1 {
		t.Errorf("the same results became %d runs: %v", len(runs), err)
	}
}

func TestSeriesRowWithABadValueIsReported(t *testing.T) {
	list, bad, err := ReadSeries(strings.NewReader(series))
	if err != nil || len(list) != 4 || len(bad) != 1 || !strings.Contains(bad[0], "dòng 5") {
		t.Errorf("%d %q %v", len(list), bad, err)
	}
	if got, ok := seriesTime("2026-12-01 10:00:00"); !ok || !got.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)) {
		t.Error(got, ok)
	}
}

func TestTwoFilesForOneMetricTakeTheNewest(t *testing.T) {
	r, _ := supplied(t, map[string]string{"z-old.json": fmt.Sprintf(sonarFile, "7"), "a-new.json": fmt.Sprintf(sonarFile, "2"),
		"evidence.yaml": "version: 1\nfiles: [{ file: z-old.json, date: 2026-11-01 }, { file: a-new.json, date: 2026-11-20 }]"})
	limit := 5.0
	r.Criteria.Thresholds.Metrics = map[string]MetricRule{"quality.blocker": {Max: &limit}}
	rep, err := r.Score()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range rep.Metrics {
		if m.Name == "quality.blocker" && (m.Value != 2 || m.Status != StatusPass) {
			t.Errorf("%+v", m)
		}
	}
}

func TestEvidenceOfTheDemoProject(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	out := t.TempDir()
	if b, err := exec.Command(node, "../../../e2e/sdlc-audit/build-fixture.mjs", out).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	var dir string
	_ = filepath.WalkDir(out, func(p string, e os.DirEntry, _ error) error {
		if e.Name() == evidenceManifest {
			dir = filepath.Dir(p)
		}
		return nil
	})
	r, _ := supplied(t, nil)
	r.State.Date, r.State.TargetVersion = "2025-10-01", "1.1.0"
	rep := importEvidence(t, r, dir)
	if got := metricsOf(t, r); got["quality.blocker demo-shop"] != 1 || got["backup.restore_ok"] != 1 || got["security_scan.medium demo-scan"] != 1 {
		t.Errorf("%v %+v", got, rep)
	}
	if len(rep.Refused) != 1 || rep.Refused[0] != (RefusedEvidence{"pentest.md", refusedMajor}) {
		t.Errorf("%+v", rep.Refused)
	}
}
