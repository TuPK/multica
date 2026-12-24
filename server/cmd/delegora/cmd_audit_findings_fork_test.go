package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

func smallAudit(t *testing.T) string {
	t.Helper()
	src := gitRepo(t, t.TempDir(), map[string]string{"a.js": "app.get('/orders', list)\n", "dossier/SRS.md": "# SRS\nProduct: Demo Shop\nVersion: 1.0.0\n## Yêu cầu chức năng\nFR-01 Xem đơn hàng\n"})
	dir := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, nil, "init", "--dir", dir, "--repo", "shop="+src)
	mustAudit(t, nil, "ingest", "--dir", dir)
	return dir
}

func batchFile(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "batch.json")
	must(t, os.WriteFile(file, []byte(content), 0o644))
	return file
}

func TestAuditFindingBatch(t *testing.T) {
	dir := smallAudit(t)
	batch := batchFile(t, `
{"criterion":"COD-1","kind":"incorrect","severity":"high","statement":"a","evidence":[{"type":"code","path":"a.js","quote":"app.get('/orders', list)"}]}
{"criterion":"COD-1","kind":"incorrect","severity":"high","statement":"b","evidence":[{"type":"code","path":"a.js","quote":"app.put('/orders', list)"}]}`)
	out, code, err := runAudit(t, "finding", "add", "--dir", dir, "--part", "code", "--file", batch)
	if err != nil || code != auditExitProblems || !strings.Contains(out, `"CODE-001"`) || !strings.Contains(out, "not in a.js") {
		t.Fatalf("%d %v %s", code, err, out)
	}
	if _, code, err = runAudit(t, "verify", "--dir", dir); err != nil || code != 0 {
		t.Errorf("%d %v", code, err)
	}
	mustAudit(t, nil, "gate", "reject", "CODE-001", "--dir", dir, "--area", "code", "--reason", "x")
	var own struct{ Criteria []sdlcaudit.CriterionState }
	mustAudit(t, &own, "criteria", "list", "--dir", dir, "--area", "code")
	if len(own.Criteria) == 0 || own.Criteria[0].PassWhen == "" || len(own.Criteria[0].Findings) != 1 {
		t.Errorf("%+v", own)
	}
	mustAudit(t, nil, "gate", "accept", "--dir", dir, "--area", "code")
	mustAudit(t, nil, "finding", "withdraw", "CODE-001", "--dir", dir, "--area", "code", "--reason", "x")
	if out := mustAudit(t, nil, "finding", "list", "--dir", dir, "--area", "code"); !strings.Contains(out, `"withdrawn"`) {
		t.Error(out)
	}
	if _, _, err := runAudit(t, "finding", "add", "--dir", dir, "--part", "code", "--file", batchFile(t, `{"criterion":"COD-1","severty":"high"}`)); err == nil || !strings.Contains(err.Error(), "severty") {
		t.Errorf("a misspelt field was accepted: %v", err)
	}
}

func TestAuditChecklistBatch(t *testing.T) {
	dir := smallAudit(t)
	var d sdlcaudit.Draft
	mustAudit(t, &d, "checklist", "draft", "srs", "--dir", dir)
	if len(d.Open) == 0 || len(d.Answered) == 0 {
		t.Fatalf("%+v", d)
	}
	batch := batchFile(t, `[{"checklist":"srs","item":"`+d.Open[0].Item+`","value":"yes","evidence":[{"type":"document","document":"SRS.md","quote":"FR-01 Xem đơn hàng"}]},{"checklist":"srs","item":"nope","value":"yes"}]`)
	out, code, err := runAudit(t, "checklist", "fill", "--dir", dir, "--part", "docs", "--file", batch)
	if err != nil || code != auditExitProblems || !strings.Contains(out, `"saved": 1`) {
		t.Fatalf("%d %v %s", code, err, out)
	}
	var s struct {
		Checklists []sdlcaudit.ChecklistStatus `json:"checklists"`
	}
	mustAudit(t, &s, "checklist", "status", "--dir", dir, "--area", "docs")
	for _, c := range s.Checklists {
		if c.Checklist == "srs" && c.Open == len(d.Open)-1 {
			return
		}
	}
	t.Errorf("%+v", s)
}

func TestAuditScore(t *testing.T) {
	dir := smallAudit(t)
	mustAudit(t, nil, "parts", "a", "b", "--dir", dir, "--area", "code")
	var rep sdlcaudit.ScoreReport
	mustAudit(t, &rep, "score", "--dir", dir)
	if rep.Verdict != sdlcaudit.VerdictFail || len(rep.Items) == 0 || len(rep.Rows) == 0 {
		t.Errorf("%+v", rep)
	}
}
