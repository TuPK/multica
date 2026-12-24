package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditReportCommands(t *testing.T) {
	dir := smallAudit(t)
	out := filepath.Join(t.TempDir(), "report")
	text := batchFile(t, `{"summary":"Tóm tắt","items":{"SRS":"Cần bổ sung"}}`)
	if got := mustAudit(t, nil, "report", "--dir", dir, "--out", out, "--text", text); !strings.Contains(got, `"bo-bao-cao.zip"`) || !strings.Contains(got, `"verdict"`) {
		t.Error(got)
	}
	if got, code, err := runAudit(t, "report", "check", "--dir", dir, "--out", out); err != nil || code != 0 {
		t.Errorf("%d %v %s", code, err, got)
	}
	// Anything recorded after the report makes it out of date.
	mustAudit(t, nil, "finding", "add", "--dir", dir, "--part", "code", "--file", batchFile(t, `{"criterion":"COD-1","kind":"incorrect","severity":"critical","statement":"a","evidence":[{"type":"code","path":"a.js","quote":"app.get('/orders', list)"}]}`))
	if got, code, err := runAudit(t, "report", "check", "--dir", dir, "--out", out); err != nil || code != auditExitProblems || !strings.Contains(got, "CODE") {
		t.Errorf("%d %v %s", code, err, got)
	}
	if _, _, err := runAudit(t, "report", "--dir", dir, "--out", out, "--text", batchFile(t, `{"verdict":"PASS"}`)); err == nil {
		t.Error("report.json set a verdict")
	}
	if _, _, err := runAudit(t, "report", "--dir", dir, "--out", filepath.Join(dir, "out"), "--text", text); err == nil {
		t.Error("the report was written into the audit")
	}
}

func TestAuditNotifyWithoutAChatDoesNothing(t *testing.T) {
	dir := smallAudit(t)
	mustAudit(t, nil, "score", "--dir", dir)
	if got := mustAudit(t, nil, "notify", "--dir", dir); !strings.Contains(got, `"skipped"`) {
		t.Error(got)
	}
}
