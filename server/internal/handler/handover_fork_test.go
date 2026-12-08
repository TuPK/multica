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
		Details:     map[string]any{"credential_kind": "tax_agent"},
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
