package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/service"
)

// blockWriteInternal makes the reversible write_internal decision block at autonomy
// level 3, the level an agentless write is gated at. The override is removed when the
// test ends.
func blockWriteInternal(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := testPool.Exec(ctx, `INSERT INTO effect_policy_override (workspace_id, autonomy_level, effect_class, reversibility, decision, set_by) VALUES ($1, 3, 'write_internal', 'reversible', 'block', $2) ON CONFLICT (workspace_id, autonomy_level, effect_class, reversibility) DO UPDATE SET decision=EXCLUDED.decision`, testWorkspaceID, testUserID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testPool.Exec(ctx, `DELETE FROM effect_policy_override WHERE workspace_id=$1 AND autonomy_level=3 AND effect_class='write_internal' AND reversibility='reversible'`, testWorkspaceID)
	})
}

// assertEffectBlockedBody checks the wire shape of a block answer: a JSON object with
// exactly an error sentence and the effect_blocked code, and nothing else.
func assertEffectBlockedBody(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("block answer is not a JSON object: %v: %s", err, rec.Body.String())
	}
	if len(body) != 2 {
		t.Fatalf("block answer has %d fields, want exactly error and code: %v", len(body), body)
	}
	if body["code"] != "effect_blocked" {
		t.Fatalf("code %v, want effect_blocked", body["code"])
	}
	if msg, _ := body["error"].(string); msg == "" {
		t.Fatalf("block answer has no error sentence: %v", body)
	}
}

// TestEffectCLIBlockedAnswersEffectBlocked: a CLI write the policy blocks answers 403
// with the effect_blocked code, never reaches the handler, and leaves a blocked event.
func TestEffectCLIBlockedAnswersEffectBlocked(t *testing.T) {
	h := *testHandler
	h.durable.Effects = &service.EffectService{Queries: testHandler.Queries, Flags: effectFlagsOn()}
	blockWriteInternal(t)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM effect_event WHERE workspace_id = $1 AND source = 'cli' AND target = 'POST /api/effect-blocked-test'`, testWorkspaceID)
	})

	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusCreated)
	})
	chain := middleware.ClientMetadata(h.EffectCLIMiddleware(next))
	req := httptest.NewRequest(http.MethodPost, "/api/effect-blocked-test", nil)
	req.Header.Set("X-Workspace-ID", testWorkspaceID)
	req.Header.Set("X-Client-Platform", "cli")
	req.Header.Set("X-User-ID", testUserID)
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("blocked CLI write status %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if reached {
		t.Fatal("blocked CLI write reached the handler")
	}
	assertEffectBlockedBody(t, rec)
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND source='cli' AND status='blocked' AND target='POST /api/effect-blocked-test'`, testWorkspaceID); n != 1 {
		t.Fatalf("blocked CLI write: %d blocked cli events, want 1", n)
	}
}

// TestPluginActionBlockAnswersEffectBlocked: an Action API write the policy blocks
// answers 403 with the effect_blocked code, stores nothing, and leaves a blocked event.
func TestPluginActionBlockAnswersEffectBlocked(t *testing.T) {
	installationID := installPluginForAction(t, []string{"storage:user"})
	h := *testHandler
	h.durable.Effects = &service.EffectService{Queries: h.Queries, Flags: effectFlagsOn()}
	blockWriteInternal(t)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM effect_event WHERE workspace_id = $1 AND source = 'plugin_action' AND target = 'PUT plugin storage' AND status = 'blocked'`, testWorkspaceID)
	})

	const countBlocked = `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND source='plugin_action' AND status='blocked' AND target='PUT plugin storage'`
	before := dbfx.Count(t, countBlocked, testWorkspaceID)
	params := map[string]string{"scope": "user", "key": "effect-blocked-test"}
	rec := httptest.NewRecorder()
	h.PutPluginStorage(rec, pluginActionRequest(http.MethodPut, "/v1/storage", installationID, map[string]any{"value": "changed"}, params))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("blocked Action API write status %d, want 403: %s", rec.Code, rec.Body.String())
	}
	assertEffectBlockedBody(t, rec)
	if after := dbfx.Count(t, countBlocked, testWorkspaceID); after != before+1 {
		t.Fatalf("blocked Action API write: blocked events before=%d after=%d, want exactly one new event", before, after)
	}
}
