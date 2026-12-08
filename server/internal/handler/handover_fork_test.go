package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/testutil"
)

type handoverSheetBody struct {
	Format string `json:"format"`
	State  string `json:"state"`
	Work   struct {
		IssueID string `json:"issue_id"`
	} `json:"work"`
}

func getHandover(t *testing.T, issueID string) *testutil.Response {
	t.Helper()
	req := withURLParam(newRequest("GET", "/api/issues/"+issueID+"/handover", nil), "id", issueID)
	return testutil.Call(t, testHandler.GetIssueHandover, req)
}

func TestHandoverRouteAnswers404WhileTheFlagIsOff(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(false)

	id := createTestIssue(t, "Handover flag off", "todo", "none")
	defer deleteTestIssue(t, id)
	getHandover(t, id).Want(http.StatusNotFound)
}

func TestHandoverRouteAnswers404WithCodeWithoutASheet(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	id := createTestIssue(t, "Handover without flow", "todo", "none")
	defer deleteTestIssue(t, id)
	var body struct {
		Code string `json:"code"`
	}
	getHandover(t, id).Want(http.StatusNotFound).JSON(&body)
	if body.Code != "handover_not_found" {
		t.Fatalf("code = %q, want handover_not_found", body.Code)
	}
}

func TestHandoverReadableByAMemberOnceSigned(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	ctx := context.Background()
	id := createTestIssue(t, "Handover signed", "todo", "none")
	defer deleteTestIssue(t, id)
	issue, err := testHandler.Queries.GetIssue(ctx, parseUUID(id))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.NewGovernanceLog().Record(ctx, testHandler.Queries, service.GovernanceEvent{
		WorkspaceID: issue.WorkspaceID,
		Kind:        service.GovernanceKindSignoff,
		ActorType:   service.GovernanceActorMember,
		ActorID:     parseUUID(testUserID),
		SubjectType: "issue",
		SubjectID:   issue.ID,
		Summary:     "Work completed with a credentialed sign-off",
		Details:     map[string]any{"record_kind": "tax_agent"},
	}); err != nil {
		t.Fatal(err)
	}
	dbfx.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, id)
	dbfx.Cleanup(t, `DELETE FROM governance_event WHERE workspace_id = $1 AND subject_id = $2`, testWorkspaceID, id)

	var sheet handoverSheetBody
	getHandover(t, id).Want(http.StatusOK).JSON(&sheet)
	if sheet.Format != service.HandoverFormat || sheet.State != service.HandoverStateCompleted || sheet.Work.IssueID != id {
		t.Fatalf("sheet = %+v", sheet)
	}
}

// TestHandoverOfAFlowRequestSignedAtDone runs a Trade request through its flow, has a credentialed member move it into
// done, and reads the sheet of the request. The sign-off entry names the kind and the record of the credential that
// signed, and the sheet shows the gates, the performers and the signer.
func TestHandoverOfAFlowRequestSignedAtDone(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	priorFlags, priorRules := testHandler.FeatureFlags, squadSignoffRules
	testHandler.FeatureFlags = regulationFlags(true)
	squadSignoffRules = func() map[string]squadSignoffRule {
		return map[string]squadSignoffRule{"tst_trade": {Credential: service.CredentialKindTaxAgent}}
	}
	t.Cleanup(func() {
		testHandler.FeatureFlags, squadSignoffRules = priorFlags, priorRules
		testPool.Exec(t.Context(), `DELETE FROM member_credential WHERE workspace_id = $1`, testWorkspaceID)
		testPool.Exec(t.Context(), `DELETE FROM governance_event WHERE workspace_id = $1 AND kind = 'signoff'`, testWorkspaceID)
	})

	f := newRehearsalFixture(t)
	dbfx.Exec(t, `UPDATE squad SET template_key = 'tst_trade' WHERE id = $1`, f.SquadID)
	request := f.newRequest(t)
	gates := f.driveToGate(t, request)
	handover := f.toHandover(t, request, gates)
	finishTask(t, handover, f.Agents.Handover, "approved")
	if st := advance(t, request).State; st.Step != "in_review" {
		t.Fatalf("step %q, want in_review", st.Step)
	}

	holdCredential(t, testUserID, service.CredentialKindTaxAgent, nil)
	updateIssueForTest(t, uuidToString(request.ID), map[string]any{"status": "done"}).Want(http.StatusOK)

	if n := dbfx.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'signoff' AND subject_id = $2`, testWorkspaceID, request.ID); n != 1 {
		t.Fatalf("sign-off entries = %d, want 1", n)
	}
	var kind, recordID string
	dbfx.QueryRow(t, `SELECT COALESCE(details->>'record_kind', ''), COALESCE(details->>'record_id', '')
		FROM governance_event WHERE workspace_id = $1 AND kind = 'signoff' AND subject_id = $2`, testWorkspaceID, request.ID).Scan(&kind, &recordID)
	var credID string
	dbfx.QueryRow(t, `SELECT id::text FROM member_credential WHERE workspace_id = $1 AND user_id = $2 AND kind = $3`, testWorkspaceID, testUserID, service.CredentialKindTaxAgent).Scan(&credID)
	if kind != service.CredentialKindTaxAgent || recordID != credID {
		t.Fatalf("sign-off entry records kind %q and record %q, want %q and %q", kind, recordID, service.CredentialKindTaxAgent, credID)
	}

	var sheet struct {
		State  string `json:"state"`
		Checks []struct {
			Step   string `json:"step"`
			Task   string `json:"task"`
			Result string `json:"result"`
		} `json:"checks"`
		Performers []struct {
			Type string `json:"type"`
		} `json:"performers"`
		Signoff *struct {
			Name           string `json:"name"`
			CredentialKind string `json:"credential_kind"`
		} `json:"signoff"`
	}
	getHandover(t, uuidToString(request.ID)).Want(http.StatusOK).JSON(&sheet)
	if sheet.State != service.HandoverStateCompleted {
		t.Fatalf("state = %q, want completed", sheet.State)
	}
	// The Trade flow has three gates: the two checks of the draft and the handover review.
	wantGates := map[string]bool{"docs_gate": false, "customs_gate": false, "handover": false}
	for _, c := range sheet.Checks {
		if _, ok := wantGates[c.Task]; !ok {
			t.Fatalf("unexpected check %s/%s in %+v", c.Step, c.Task, sheet.Checks)
		}
		if c.Result != service.HandoverResultPass {
			t.Fatalf("gate %s/%s result %q, want pass", c.Step, c.Task, c.Result)
		}
		wantGates[c.Task] = true
	}
	for task, seen := range wantGates {
		if !seen {
			t.Fatalf("gate %s is missing from the checks %+v", task, sheet.Checks)
		}
	}
	if len(sheet.Performers) == 0 {
		t.Fatal("performers are empty; the flow's work tasks must be listed")
	}
	if sheet.Signoff == nil || sheet.Signoff.Name == "" || sheet.Signoff.CredentialKind != service.CredentialKindTaxAgent {
		t.Fatalf("signoff = %+v, want a named signer with the tax_agent kind", sheet.Signoff)
	}
}
