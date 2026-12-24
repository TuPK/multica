package sdlcaudit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// auditRun is a started run with one source file and a small dossier.
func auditRun(t *testing.T) *Run {
	t.Helper()
	src := repo(t, map[string]string{
		"a.js":           "// shop\napp.get('/orders', list)\napp.post('/orders/:id/cancel', cancel)\n",
		"config.yaml":    "db_password: Sup3rSecret99\nport: 80\n",
		"dossier/SRS.md": srs + "Người phê duyệt: Trần B\n",
	})
	return start(t, InitOptions{Repos: map[string]string{"shop": src}, DossierPath: filepath.Join(src, "dossier")})
}

func codeEvidence(line int, quote string) Evidence {
	return Evidence{Type: "code", Path: "a.js", Line: line, Quote: quote}
}

func goodFinding() Finding {
	return Finding{Criterion: "COD-1", Kind: "incorrect", Severity: "high", Statement: "x", Evidence: []Evidence{codeEvidence(2, "app.get('/orders', list)")}}
}

func addFinding(t *testing.T, r *Run, part string, f Finding) Finding {
	t.Helper()
	f, err := r.AddFinding(part, f)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAddFindingRefusals(t *testing.T) {
	r := auditRun(t)
	for name, c := range map[string]struct {
		change func(*Finding)
		want   string
	}{
		"no evidence":             {func(f *Finding) { f.Evidence = nil }, "at least one piece of evidence"},
		"unknown criterion":       {func(f *Finding) { f.Criterion = "C99" }, "C99"},
		"unknown severity":        {func(f *Finding) { f.Severity = "major" }, "severity"},
		"no statement":            {func(f *Finding) { f.Statement = " " }, "statement"},
		"missing without absence": {func(f *Finding) { f.Kind = "missing" }, "absence"},
		"changed quote":           {func(f *Finding) { f.Evidence[0].Quote = "app.get('/order', list)" }, "not in a.js"},
		"empty quote":             {func(f *Finding) { f.Evidence[0].Quote = "" }, "too short"},
		"unknown file":            {func(f *Finding) { f.Evidence[0].Path = "../../state.json" }, "no file"},
		"unknown run":             {func(f *Finding) { f.Evidence = []Evidence{{Type: "run", RunID: "../x"}} }, "run_id"},
	} {
		f := goodFinding()
		c.change(&f)
		if _, err := r.AddFinding("code", f); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if all, err := r.Findings(); err != nil || slices.ContainsFunc(all, func(f Finding) bool { return strings.HasPrefix(f.ID, "CODE") }) {
		t.Errorf("a refused finding was stored: %v %v", all, err)
	}
}

func TestMissingFindingTakesItsWordsFromTheSearch(t *testing.T) {
	r := auditRun(t)
	rec, err := r.Search([]string{"SRS"}, []string{"/cancel"})
	if err != nil || rec.Total != 0 {
		t.Fatal(rec, err)
	}
	f := goodFinding()
	f.Kind, f.Evidence = "missing", append(f.Evidence, Evidence{Type: "absence", SearchID: rec.ID})
	f = addFinding(t, r, "code-2", f)
	if f.ID != "CODE-2-001" || !slices.Equal(f.Evidence[1].Queries, []string{"/cancel"}) || f.Evidence[0].Commit == "" {
		t.Errorf("%+v", f)
	}
}

func TestCheckNeedsEvidenceOrAReason(t *testing.T) {
	r := auditRun(t)
	if _, err := r.AddCheck("code", Check{Criterion: "COD-1", Status: StatusPass}); err == nil {
		t.Error("PASS without evidence was stored")
	}
	if _, err := r.AddCheck("code", Check{Criterion: "COD-1", Status: StatusNotApplicable}); err == nil {
		t.Error("NOT_APPLICABLE without a reason was stored")
	}
	if _, err := r.AddCheck("code", Check{Criterion: "COD-1", Status: StatusPass, Evidence: goodFinding().Evidence}); err != nil {
		t.Error(err)
	}
}

func TestFinalCheckReplacesThoseOfTheParts(t *testing.T) {
	r := auditRun(t)
	for _, part := range []string{"code-1", "code-2", "final-code"} {
		if _, err := r.AddCheck(part, Check{Criterion: "COD-1", Status: StatusNotAssessed, Reason: part}); err != nil {
			t.Fatal(err)
		}
		checks, _ := r.Checks()
		if want := map[string]int{"code-1": 1, "code-2": 2, "final-code": 1}[part]; len(checks) != want {
			t.Errorf("after %s: %+v", part, checks)
		}
	}
}

func TestFindingsFromParallelPartsDoNotCollide(t *testing.T) {
	r := auditRun(t)
	other := goodFinding()
	other.Evidence = []Evidence{codeEvidence(3, "app.post('/orders/:id/cancel', cancel)")}
	a := addFinding(t, r, "code-1", goodFinding())
	b := addFinding(t, r, "code-2", goodFinding()) // the same place: a duplicate
	c := addFinding(t, r, "code-2", other)
	if a.ID == b.ID || b.ID == c.ID {
		t.Fatal(a.ID, b.ID, c.ID)
	}
	if got := codeFindings(t, r); !slices.Equal(got, []string{"CODE-1-001", "CODE-2-002"}) {
		t.Error(got)
	}
	// Withdrawing the first must not hide the second report of the same defect.
	if _, err := r.ReviseFinding("code", Finding{ID: a.ID, Status: "withdrawn", Note: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := codeFindings(t, r); !slices.Contains(got, "CODE-2-001") {
		t.Error(got)
	}
}

func codeFindings(t *testing.T, r *Run) []string {
	t.Helper()
	all, err := r.Findings()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range all {
		if strings.HasPrefix(f.ID, "CODE") {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

func TestRevisedFindingReplacesTheOldOne(t *testing.T) {
	r := auditRun(t)
	f := addFinding(t, r, "code", goodFinding())
	if _, err := r.ReviseFinding("code", Finding{ID: f.ID, Status: "withdrawn"}); err == nil {
		t.Error("withdrawn without a note")
	}
	if _, err := r.ReviseFinding("code", Finding{ID: f.ID, Severity: "low"}); err != nil {
		t.Fatal(err)
	}
	all, _ := r.allFindings()
	if got := all[f.ID]; got.Severity != "low" || got.Revision != 2 || got.Statement != "x" {
		t.Errorf("%+v", got)
	}
}

func TestRejectionAppliesOnlyToTheRevisionItRead(t *testing.T) {
	r := auditRun(t)
	f := addFinding(t, r, "code", goodFinding())
	if err := r.Reject("code", f.ID, ""); err == nil {
		t.Error("a rejection without a reason")
	}
	if err := r.Reject("code", "CODE-404", "x"); err == nil {
		t.Error("a rejection of nothing")
	}
	if err := r.Reject("code", f.ID, "severity is too high"); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Rejected(); got[f.ID] != "severity is too high" {
		t.Error(got)
	}
	if _, err := r.ReviseFinding("code", Finding{ID: f.ID, Severity: "low"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Rejected(); len(got) != 0 {
		t.Error(got)
	}
	if err := r.Accept("code", []string{f.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Reviewed(); len(got) != 1 {
		t.Error(got)
	}
}

func TestGateSampleIsStableForOneSeed(t *testing.T) {
	r := auditRun(t)
	var lines strings.Builder
	for i := range 40 {
		lines.WriteString(fmt.Sprintf("const v%d = %d\n", i, i))
	}
	if err := os.WriteFile(filepath.Join(r.SourceDir("shop", "target"), "b.js"), []byte(lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		f := goodFinding()
		f.Evidence = []Evidence{{Type: "code", Path: "b.js", Quote: fmt.Sprintf("const v%d = %d", i, i)}}
		if f.Severity = "low"; i < 3 {
			f.Severity = "critical"
		}
		addFinding(t, r, "code", f)
	}
	a, err := r.GateSample("code")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := r.GateSample("code")
	if len(a.Findings) != 3+8 || !slices.Equal(a.Findings, b.Findings) || !slices.Contains(a.Findings, "CODE-002") {
		t.Errorf("%v\n%v", a, b)
	}
	if other, _ := r.GateSample("perf"); len(other.Findings) != 0 {
		t.Error(other)
	}
	r.State.Seed++
	if c, _ := r.GateSample("code"); slices.Equal(a.Findings, c.Findings) {
		t.Error("another seed picks the same findings")
	}
}
