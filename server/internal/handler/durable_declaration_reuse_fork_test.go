package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/connectedapps"
)

// declareShareAgain declares the same share as declareWaitingShare and returns the response.
func declareShareAgain(t *testing.T, f *appsFixture, target, ref string) DeclareEffectResponse {
	t.Helper()
	w := httptest.NewRecorder()
	f.h.DeclareEffect(w, effectAPIRequest(t, http.MethodPost, "/api/effects/declare", testUserID, f.taskID, map[string]any{
		"class": connectedapps.EffectShare, "target": "github:TuPK/mua_ngon_ecommerce:" + target,
		"summary": "Fast-forward origin/" + target + " to " + ref, "ref": ref,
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

// Declaring an action again while the same action still waits for a decision returns that
// waiting intent. A new intent would ask the person to approve the same action once more.
func TestRedeclaringWaitingActionReusesItsIntent(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	first := declareWaitingShare(t, f, "origin/main", "4347f36")
	again := declareShareAgain(t, f, "origin/main", "4347f36")
	if again.Decision != connectedapps.PolicyRehearse || again.IntentID == nil || *again.IntentID != first {
		t.Fatalf("redeclare = %+v, want rehearse with the waiting intent %s", again, first)
	}
}

// An approval covers one declaration. The agent that declares the approved action after it
// is woken gets allow with the approved intent, once: the intent is used up, and a later
// declaration of the same action waits for a new decision.
func TestApprovedActionIsAllowedOnceThenWaitsAgain(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "origin/main", "4347f36")
	if _, err := f.h.durable.Intents.ApproveAsPerson(context.Background(), parseUUID(testWorkspaceID), parseUUID(testUserID), parseUUID(id), nil, ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	got := declareShareAgain(t, f, "origin/main", "4347f36")
	if got.Decision != connectedapps.PolicyAllow || got.IntentID == nil || *got.IntentID != id {
		t.Fatalf("declare after approval = %+v, want allow with intent %s", got, id)
	}
	if state := intentStateOf(t, id); state != "executed" {
		t.Fatalf("approved intent state = %q, want executed once it is used", state)
	}
	later := declareShareAgain(t, f, "origin/main", "4347f36")
	if later.Decision != connectedapps.PolicyRehearse || later.IntentID == nil || *later.IntentID == id {
		t.Fatalf("declare after use = %+v, want rehearse with a new intent", later)
	}
}

// Before this fix a repeated declaration made a new pending intent for the same action, so an
// issue can hold an approved intent and a newer pending copy of it. The approval is the one
// that counts: the declaration uses it, not the copy.
func TestApprovedActionIsUsedEvenWhenAPendingCopyIsNewer(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "origin/main", "4347f36")
	ctx := context.Background()
	if _, err := f.h.durable.Intents.ApproveAsPerson(ctx, parseUUID(testWorkspaceID), parseUUID(testUserID), parseUUID(id), nil, ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO effect_intent (workspace_id, task_id, agent_id, issue_id, source, target,
		effect_class, reversibility, call, call_sha256, preview, rationale, expires_at, batch_key)
		SELECT workspace_id, task_id, agent_id, issue_id, source, target, effect_class, reversibility, call, call_sha256,
		preview, rationale, expires_at, batch_key FROM effect_intent WHERE id = $1`, id); err != nil {
		t.Fatalf("insert newer pending copy: %v", err)
	}
	got := declareShareAgain(t, f, "origin/main", "4347f36")
	if got.Decision != connectedapps.PolicyAllow || got.IntentID == nil || *got.IntentID != id {
		t.Fatalf("declare = %+v, want allow with the approved intent %s, not the newer pending copy", got, id)
	}
}

// A declined action stays declined. Declaring the same action again answers block with the
// declined intent, and creates no new intent to ask the person about again.
func TestDeclinedActionIsNotDeclaredAgain(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "origin/main", "4347f36")
	if _, err := f.h.durable.Intents.RejectAsPerson(context.Background(), parseUUID(testWorkspaceID), parseUUID(testUserID), parseUUID(id), "không đẩy lúc này"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	got := declareShareAgain(t, f, "origin/main", "4347f36")
	if got.Decision != connectedapps.PolicyBlock || got.IntentID == nil || *got.IntentID != id {
		t.Fatalf("declare after decline = %+v, want block with the declined intent %s", got, id)
	}
	var n int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM effect_intent WHERE issue_id = (SELECT issue_id FROM effect_intent WHERE id = $1) AND state = 'pending'`, id).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Fatalf("pending intents after decline = %d, want 0: a declined action must not ask again", n)
	}
}
