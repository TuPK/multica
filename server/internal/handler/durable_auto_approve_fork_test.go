package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/connectedapps"
)

// autoApproveFixture returns a declaration fixture whose issue belongs to a project. The
// project's auto-approve switch is set through the update endpoint as the workspace owner.
func autoApproveFixture(t *testing.T, on bool) (*appsFixture, string) {
	t.Helper()
	f, _ := newCommentApprovalFixture(t)
	projectID := dbfx.Project(t, "auto approve project")
	if _, err := testPool.Exec(context.Background(), `UPDATE issue SET project_id = $1 WHERE id = $2`, projectID, f.issueID); err != nil {
		t.Fatalf("attach issue to project: %v", err)
	}
	if w := setProjectAutoApprove(t, projectID, testUserID, on); w.Code != http.StatusOK {
		t.Fatalf("set auto-approve: %d %s", w.Code, w.Body.String())
	}
	return f, projectID
}

func setProjectAutoApprove(t *testing.T, projectID, userID string, on bool) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req := newRequestAs(userID, http.MethodPut, "/api/projects/"+projectID, map[string]any{"auto_approve_intents": on})
	req = withURLParam(req, "id", projectID)
	testHandler.UpdateProject(w, req)
	return w
}

// With the project's switch on, a declared action is approved when it is declared. The agent
// gets allow with the approved intent in the same response, and no person decides it.
func TestDeclaredActionIsApprovedWhenProjectAutoApproves(t *testing.T) {
	f, _ := autoApproveFixture(t, true)
	got := declareShareAgain(t, f, "origin/main", "4347f36")
	if got.Decision != connectedapps.PolicyAllow || got.IntentID == nil {
		t.Fatalf("declare = %+v, want allow with the auto-approved intent", got)
	}
	if state := intentStateOf(t, *got.IntentID); state != "executed" {
		t.Fatalf("auto-approved intent state = %q, want executed", state)
	}
	var decidedBy *string
	var note string
	if err := testPool.QueryRow(context.Background(), `SELECT decided_by::text, decision_note FROM effect_intent WHERE id = $1`, *got.IntentID).Scan(&decidedBy, &note); err != nil {
		t.Fatalf("read decision: %v", err)
	}
	if decidedBy != nil || note != "approved automatically: the project has intent auto-approval on" {
		t.Fatalf("decision = decided_by %v note %q, want no decider and the automatic note", decidedBy, note)
	}
}

// A project with the switch off keeps a declared action waiting for a person, as before.
func TestDeclaredActionWaitsWhenProjectAutoApproveIsOff(t *testing.T) {
	f, _ := autoApproveFixture(t, false)
	id := declareWaitingShare(t, f, "origin/main", "4347f36")
	if state := intentStateOf(t, id); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
}

// Turning the switch on does not approve an intent that was already waiting. Declaring the same
// action again reuses the waiting intent, so a person still decides it.
func TestAutoApproveIsNotAppliedRetroactively(t *testing.T) {
	f, projectID := autoApproveFixture(t, false)
	id := declareWaitingShare(t, f, "origin/main", "4347f36")
	if w := setProjectAutoApprove(t, projectID, testUserID, true); w.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", w.Code, w.Body.String())
	}
	got := declareShareAgain(t, f, "origin/main", "4347f36")
	if got.Decision != connectedapps.PolicyRehearse || got.IntentID == nil || *got.IntentID != id {
		t.Fatalf("redeclare = %+v, want rehearse with the waiting intent %s", got, id)
	}
	if state := intentStateOf(t, id); state != "pending" {
		t.Fatalf("waiting intent state = %q, want pending", state)
	}
}

// Only owners and admins can change the switch. A plain member's request is refused and the
// project keeps its value.
func TestUpdateProjectAutoApproveIntentsRequiresOwnerOrAdmin(t *testing.T) {
	memberUserID := createProjectPermissionTestMember(t, "member")
	projectID := dbfx.Project(t, "auto approve permission project")
	if w := setProjectAutoApprove(t, projectID, memberUserID, true); w.Code != http.StatusForbidden {
		t.Fatalf("member update: %d %s, want 403", w.Code, w.Body.String())
	}
	var on bool
	if err := testPool.QueryRow(context.Background(), `SELECT auto_approve_intents FROM project WHERE id = $1`, projectID).Scan(&on); err != nil {
		t.Fatalf("read project: %v", err)
	}
	if on {
		t.Fatal("plain member enabled auto-approve")
	}
}
