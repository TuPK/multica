package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/connectedapps"
)

// A declared write that the policy holds for confirmation (an L1 agent's compensable write, such
// as a push to main) is waiting for the person. It must leave an intent in the Inbox that the
// person can approve, as a rehearsed hold does. Without one the agent waits and nothing can be
// approved: a comment approval finds no waiting action.
func TestConfirmHoldCreatesAnIntentToApprove(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	w := httptest.NewRecorder()
	f.h.DeclareEffect(w, effectAPIRequest(t, http.MethodPost, "/api/effects/declare", testUserID, f.taskID, map[string]any{
		"class": connectedapps.EffectWrite, "reversibility": connectedapps.ReversibilityCompensable,
		"target": "git:origin/main", "summary": "Fast-forward origin/main to 79761a6", "ref": "79761a6",
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("declare: %d %s", w.Code, w.Body.String())
	}
	var out DeclareEffectResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Decision != connectedapps.PolicyConfirm {
		t.Fatalf("decision = %q, want confirm", out.Decision)
	}
	if out.IntentID == nil {
		t.Fatalf("confirm hold returned no intent id, so the person has nothing to approve")
	}
	if state := intentStateOf(t, *out.IntentID); state != "pending" {
		t.Fatalf("intent state = %q, want pending", state)
	}
}
