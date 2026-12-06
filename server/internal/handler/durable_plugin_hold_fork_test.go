package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// seedAwaitingPluginEvent writes the effect event a plugin write gets when the policy holds it.
func seedAwaitingPluginEvent(t *testing.T, target string) string {
	t.Helper()
	return dbfx.Insert(t, "effect_event", testutil.Cols{
		"workspace_id": testWorkspaceID, "member_id": testUserID, "source": "plugin_action",
		"target": target, "effect_class": "write_internal", "reversibility": "reversible",
		"decision": "confirm", "status": "awaiting", "summary": "plugin action: " + target,
	})
}

// heldPluginRequest is the same PATCH the plugin sends on each attempt.
func heldPluginRequest(t *testing.T) *http.Request {
	t.Helper()
	return httptest.NewRequest(http.MethodPatch, "/api/issues/1", strings.NewReader(`{"title":"held"}`))
}

// A held Action API write waits in the Inbox: it does not run until an owner approves it, and it
// runs once after the approval. A later identical request is held again.
func TestHeldPluginWriteRunsOnceAfterApproval(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	ws := parseUUID(testWorkspaceID)
	const target = "PATCH issue"

	w := httptest.NewRecorder()
	if f.h.pluginHeldWrite(w, heldPluginRequest(t), ws, target, parseUUID(seedAwaitingPluginEvent(t, target))) {
		t.Fatalf("a held write ran before approval")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("held status = %d, want 403", w.Code)
	}
	var id string
	if err := testPool.QueryRow(context.Background(),
		`SELECT id::text FROM effect_intent WHERE source = 'plugin_action' AND target = $1 ORDER BY created_at DESC LIMIT 1`, target).Scan(&id); err != nil {
		t.Fatalf("read intent: %v", err)
	}
	if !strings.Contains(w.Body.String(), id) {
		t.Fatalf("403 body %q does not name intent %s", w.Body.String(), id)
	}
	if state := intentStateOf(t, id); state != "pending" {
		t.Fatalf("intent state = %q, want pending", state)
	}

	// A repeat while it waits does not open a second intent. The database is shared between tests,
	// so the count is taken before and after, not in total.
	pendingBefore := dbfx.Count(t, `SELECT count(*) FROM effect_intent WHERE source = 'plugin_action' AND target = $1 AND state = 'pending'`, target)
	w2 := httptest.NewRecorder()
	if f.h.pluginHeldWrite(w2, heldPluginRequest(t), ws, target, parseUUID(seedAwaitingPluginEvent(t, target))) {
		t.Fatalf("a waiting write ran")
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_intent WHERE source = 'plugin_action' AND target = $1 AND state = 'pending'`, target); n != pendingBefore {
		t.Fatalf("pending plugin intents went from %d to %d, want no new intent", pendingBefore, n)
	}

	if _, err := f.h.durable.Intents.ApproveAsPerson(context.Background(), ws, parseUUID(testUserID), parseUUID(id), nil, ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if state := intentStateOf(t, id); state != "approved" {
		t.Fatalf("approved intent state = %q, want approved (the platform does not run a plugin write)", state)
	}

	if !f.h.pluginHeldWrite(httptest.NewRecorder(), heldPluginRequest(t), ws, target, parseUUID(seedAwaitingPluginEvent(t, target))) {
		t.Fatalf("the retry after approval did not run")
	}
	if state := intentStateOf(t, id); state != "executed" {
		t.Fatalf("intent state after the retry = %q, want executed", state)
	}

	// After the approval is used up, the same request is held again as a new intent.
	intentsBefore := dbfx.Count(t, `SELECT count(*) FROM effect_intent WHERE source = 'plugin_action' AND target = $1`, target)
	w3 := httptest.NewRecorder()
	if f.h.pluginHeldWrite(w3, heldPluginRequest(t), ws, target, parseUUID(seedAwaitingPluginEvent(t, target))) {
		t.Fatalf("a second identical write ran on one approval")
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_intent WHERE source = 'plugin_action' AND target = $1`, target); n != intentsBefore+1 {
		t.Fatalf("plugin intents went from %d to %d, want one new hold", intentsBefore, n)
	}
}
