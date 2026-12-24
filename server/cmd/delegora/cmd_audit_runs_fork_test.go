package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const orderCase = `- { id: TC-1, requirement: FR-01, title: Orders are listed, steps: [Open the list], expected: [One row for each order] }
`

func TestAuditWebWithoutAnEnvironment(t *testing.T) {
	dir := smallAudit(t)
	mustAudit(t, nil, "trace", "--dir", dir)
	file := filepath.Join(t.TempDir(), "web-cases.yaml")
	must(t, os.WriteFile(file, []byte(orderCase+"- { id: TC-2, title: No requirement }\n"), 0o644))
	if out, code, err := runAudit(t, "web", "check", file, "--dir", dir); err != nil || code != auditExitProblems || !strings.Contains(out, "TC-2: no requirement") {
		t.Fatalf("%d %v %s", code, err, out)
	}
	if _, _, err := runAudit(t, "web", "run", "--dir", dir, "--scripts", t.TempDir()); err == nil {
		t.Error("cases with problems were stored")
	}
	must(t, os.WriteFile(file, []byte(orderCase), 0o644))
	mustAudit(t, nil, "web", "check", file, "--dir", dir)
	var res struct {
		ID, Status string
		Cases      []struct{ Status, Reason string }
	}
	mustAudit(t, &res, "web", "run", "--dir", dir, "--scripts", t.TempDir())
	if res.ID != "web-1" || res.Status != "NOT_RUN" || len(res.Cases) != 1 || !strings.Contains(res.Cases[0].Reason, "base_url") {
		t.Errorf("%+v", res)
	}
	mustAudit(t, &res, "run", "status", "web-1", "--dir", dir)
	if _, _, err := runAudit(t, "run", "exclude", "web-1", "--dir", dir, "--file", "result.json"); err == nil {
		t.Error("a file was left out without a reason")
	}
}

func TestAuditEvidence(t *testing.T) {
	dir, files := smallAudit(t), t.TempDir()
	must(t, os.WriteFile(filepath.Join(files, "sonar.json"), []byte(`{"component":{"key":"s","measures":[{"metric":"blocker_violations","value":"1"}]}}`), 0o644))
	var rep struct {
		Accepted []struct{ File string }
		Metrics  int
	}
	mustAudit(t, &rep, "evidence", "import", "--dir", dir)
	if len(rep.Accepted) != 0 {
		t.Errorf("%+v", rep)
	}
	mustAudit(t, &rep, "evidence", "import", files, "--dir", dir)
	mustAudit(t, &rep, "evidence", "status", "--dir", dir)
	if len(rep.Accepted) != 1 || rep.Metrics != 1 {
		t.Errorf("%+v", rep)
	}
}
