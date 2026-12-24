package sdlcaudit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func brokenReasons(t *testing.T, r *Run) string {
	t.Helper()
	rep, err := r.Verify()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range rep.Broken {
		out = append(out, b.FindingID+": "+b.Reason)
	}
	return strings.Join(out, "\n")
}

func TestVerifyBreaksOnOneChangedCharacter(t *testing.T) {
	r := auditRun(t)
	f := addFinding(t, r, "code", goodFinding())
	if got := brokenReasons(t, r); got != "" {
		t.Fatal(got)
	}
	f.Revision, f.Evidence[0].Quote = 2, "app.get('/orders', lisT)"
	if err := appendJSONL(r.path("findings-code.jsonl"), f); err != nil {
		t.Fatal(err)
	}
	if got := brokenReasons(t, r); !strings.Contains(got, "CODE-001: the quote is not in a.js") {
		t.Error(got)
	}
}

func TestVerifyReadsQuoteAtThePinnedCommit(t *testing.T) {
	r := auditRun(t)
	addFinding(t, r, "code", goodFinding())
	if err := os.WriteFile(filepath.Join(r.State.Sources[0].Path, "a.js"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := brokenReasons(t, r); got != "" {
		t.Error(got)
	}
}

func TestMovedQuote(t *testing.T) {
	r := auditRun(t)
	f := goodFinding()
	f.Evidence[0].Line = 9
	if f = addFinding(t, r, "code", f); f.Evidence[0].Line != 2 {
		t.Errorf("the line was not corrected: %+v", f.Evidence[0])
	}
	f.Revision, f.Evidence[0].Line = 2, 3
	if err := appendJSONL(r.path("findings-code.jsonl"), f); err != nil {
		t.Fatal(err)
	}
	if got := brokenReasons(t, r); !strings.Contains(got, "on line 2 of a.js, not on line 3") {
		t.Error(got)
	}
	// A quote may run over a line break and be spaced differently.
	f = goodFinding()
	f.Evidence[0].Quote = "list)   app.post('/orders/:id/cancel',"
	if f = addFinding(t, r, "code", f); f.Evidence[0].Line != 2 {
		t.Error(f.Evidence[0])
	}
}

func TestVerifyAbsenceRerunsTheQueries(t *testing.T) {
	r := auditRun(t)
	f := goodFinding()
	f.Kind, f.Evidence = "missing", []Evidence{{Type: "absence", Scope: []string{"SRS"}, Queries: []string{"/cancel"}}}
	addFinding(t, r, "code", f)
	docs, _ := r.Documents()
	docs[0].Sections[0].Text += "\nPOST /orders/{id}/CANCEL"
	if err := r.writeDocuments("docs", docs); err != nil {
		t.Fatal(err)
	}
	if got := brokenReasons(t, r); !strings.Contains(got, `"/cancel" is found in SRS.md`) {
		t.Error(got)
	}
	docs[0].Sections, docs[0].Unreadable = nil, "no text layer"
	if err := r.writeDocuments("docs", docs); err != nil {
		t.Fatal(err)
	}
	if got := brokenReasons(t, r); !strings.Contains(got, "nothing is proved absent") {
		t.Error(got)
	}
}

func TestVerifyMasksSecretsInQuotes(t *testing.T) {
	r := auditRun(t)
	f := goodFinding()
	f.Criterion, f.Statement = "OPS-1", "db_password: Sup3rSecret99 is in the code"
	f.Evidence = []Evidence{{Type: "code", Path: "config.yaml", Line: 1, Quote: "db_password: Sup3rSecret99"}}
	f = addFinding(t, r, "ops", f)
	raw, _ := os.ReadFile(r.path("findings-ops.jsonl"))
	if strings.Contains(string(raw), "Sup3rSecret99") || !strings.Contains(f.Evidence[0].Quote, "****") {
		t.Errorf("the secret is stored: %s", raw)
	}
	if got := brokenReasons(t, r); got != "" {
		t.Error(got)
	}
}

func TestVerifyRunEvidenceNeedsAnExistingCase(t *testing.T) {
	r := auditRun(t)
	if err := writeJSON(r.path("runs", "R1", "result.json"), RunResult{ID: "R1", Cases: []CaseResult{{ID: "TC-01"}}}); err != nil {
		t.Fatal(err)
	}
	f := goodFinding()
	f.Evidence = []Evidence{{Type: "run", RunID: "R1", CaseID: "TC-02"}}
	if _, err := r.AddFinding("test", f); err == nil || !strings.Contains(err.Error(), "no case TC-02") {
		t.Error(err)
	}
	f.Evidence[0].CaseID = "TC-01"
	addFinding(t, r, "test", f)
}

func TestDocumentQuoteNamesItsSection(t *testing.T) {
	r := auditRun(t)
	f := goodFinding()
	f.Evidence = []Evidence{{Type: "document", Document: "SRS.md", Quote: "FR-02 Hủy đơn"}}
	if f = addFinding(t, r, "docs", f); f.Evidence[0].Section == "" {
		t.Errorf("%+v", f.Evidence[0])
	}
	for _, e := range []Evidence{
		{Type: "document", Document: "SRS.md", Section: "9.9", Quote: "Hủy đơn"},
		{Type: "document", Document: "LLD.md", Quote: "Hủy đơn"},
		{Type: "document", Document: "SRS.md", Quote: "Hủy đơn hàng"},
	} {
		if err := r.holds(e); err == nil {
			t.Errorf("%+v holds", e)
		}
	}
}
