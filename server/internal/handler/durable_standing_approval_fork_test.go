package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/testutil"
)

// insertMemberCommentNow stores a comment the owner wrote on the issue now, as the comment endpoint
// does, so a declaration that follows can find it.
func insertMemberCommentNow(t *testing.T, f *appsFixture, content string) {
	t.Helper()
	dbfx.Insert(t, "comment", testutil.Cols{
		"issue_id": f.issueID, "workspace_id": testWorkspaceID,
		"author_type": "member", "author_id": testUserID, "content": content,
	})
}

// declareConfirmedPush declares a compensable write to origin/main, which an L1 agent holds for
// confirmation, and returns the response.
func declareConfirmedPush(t *testing.T, f *appsFixture, ref string) DeclareEffectResponse {
	t.Helper()
	w := httptest.NewRecorder()
	f.h.DeclareEffect(w, effectAPIRequest(t, http.MethodPost, "/api/effects/declare", testUserID, f.taskID, map[string]any{
		"class": connectedapps.EffectWrite, "reversibility": connectedapps.ReversibilityCompensable,
		"target": "git:origin/main", "summary": "Fast-forward origin/main to " + ref, "ref": ref,
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("declare: %d %s", w.Code, w.Body.String())
	}
	var out DeclareEffectResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

// An owner's approval written before the agent declares the action carries to that declaration:
// the agent runs it at once, with no second comment.
func TestStandingApprovalCarriesToTheNextDeclaration(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	insertMemberCommentNow(t, f, "tôi duyệt, hãy push ngay")

	got := declareConfirmedPush(t, f, "79761a6")
	if got.Decision != connectedapps.PolicyAllow || got.Status != "approved" || got.IntentID == nil {
		t.Fatalf("declare = %+v, want allow with status approved and an intent", got)
	}
	if state := intentStateOf(t, *got.IntentID); state != "executed" {
		t.Fatalf("intent state = %q, want executed once the agent runs it", state)
	}
}

// A standing approval covers one declaration. The next declaration of the same action waits again.
func TestStandingApprovalIsUsedOnce(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	insertMemberCommentNow(t, f, "tôi duyệt, hãy push ngay")
	first := declareConfirmedPush(t, f, "79761a6")
	if first.Decision != connectedapps.PolicyAllow {
		t.Fatalf("first declare = %+v, want allow", first)
	}

	again := declareConfirmedPush(t, f, "79761a6")
	if again.Decision != connectedapps.PolicyConfirm || again.IntentID == nil || *again.IntentID == *first.IntentID {
		t.Fatalf("declare after use = %+v, want confirm with a new intent", again)
	}
	if state := intentStateOf(t, *again.IntentID); state != "pending" {
		t.Fatalf("new intent state = %q, want pending", state)
	}
}

// An approval that names another reference is about another action and does not carry.
func TestStandingApprovalNamingAnotherRefDoesNotCarry(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	insertMemberCommentNow(t, f, "tôi cho phép push 4347f36")

	got := declareConfirmedPush(t, f, "79761a6")
	if got.Decision != connectedapps.PolicyConfirm || got.IntentID == nil {
		t.Fatalf("declare = %+v, want confirm waiting for a new decision", got)
	}
}
