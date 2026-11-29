package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/service"
)

func TestPluginActionWritesLogOneEvent(t *testing.T) {
	installationID := installPluginForAction(t, []string{"issues:read", "issues:write", "comments:write", "storage:user"})
	issueID := createTestIssue(t, "Effect log action", "todo", "none")
	h := *testHandler
	h.durable.Effects = &service.EffectService{Queries: h.Queries, Flags: effectFlagsOn()}

	cases := []struct {
		name, method, target string
		body                 any
		params               map[string]string
		handle               http.HandlerFunc
		status               int
	}{
		{"patch issue", http.MethodPatch, "PATCH issue", map[string]any{"title": "Updated"}, map[string]string{"issue_ref": issueID}, h.PatchPluginIssue, http.StatusOK},
		{"create comment", http.MethodPost, "POST issue comment", map[string]any{"content": "Effect test"}, map[string]string{"issue_ref": issueID}, h.CreatePluginComment, http.StatusCreated},
		{"put storage", http.MethodPut, "PUT plugin storage", map[string]any{"value": "test"}, map[string]string{"scope": "user", "key": "effect-test"}, h.PutPluginStorage, http.StatusNoContent},
		{"delete storage", http.MethodDelete, "DELETE plugin storage", nil, map[string]string{"scope": "user", "key": "effect-test"}, h.DeletePluginStorage, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND source='plugin_action' AND target=$2`, testWorkspaceID, tc.target)
			rec := httptest.NewRecorder()
			tc.handle(rec, pluginActionRequest(tc.method, "/v1/effect-test", installationID, tc.body, tc.params))
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			after := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND source='plugin_action' AND target=$2`, testWorkspaceID, tc.target)
			if after != before+1 {
				t.Fatalf("event count before=%d after=%d, want exactly one new event", before, after)
			}
			var id string
			var class, status string
			if err := testPool.QueryRow(context.Background(), `SELECT id, effect_class, status FROM effect_event WHERE workspace_id=$1 AND source='plugin_action' AND target=$2 ORDER BY created_at DESC LIMIT 1`, testWorkspaceID, tc.target).Scan(&id, &class, &status); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				testPool.Exec(context.Background(), `DELETE FROM effect_event WHERE workspace_id=$1 AND id=$2`, testWorkspaceID, id)
			})
			if class != "write_internal" || status != "executed" {
				t.Fatalf("event class=%q status=%q, want write_internal/executed", class, status)
			}
		})
	}
}

func TestPluginActionStorageRequiresApproval(t *testing.T) {
	installationID := installPluginForAction(t, []string{"storage:user"})
	ctx := context.Background()
	params := map[string]string{"scope": "user", "key": "approval-test"}
	for _, decision := range []string{"confirm", "rehearse"} {
		t.Run(decision, func(t *testing.T) {
			h := *testHandler
			h.durable.Effects = &service.EffectService{Queries: h.Queries, Flags: effectFlagsOn()}
			initial := httptest.NewRecorder()
			testHandler.PutPluginStorage(initial, pluginActionRequest(http.MethodPut, "/v1/storage", installationID, map[string]any{"value": "original"}, params))
			if initial.Code != http.StatusNoContent {
				t.Fatalf("seed: %d %s", initial.Code, initial.Body.String())
			}
			_, err := testPool.Exec(ctx, `INSERT INTO effect_policy_override (workspace_id, autonomy_level, effect_class, reversibility, decision, set_by) VALUES ($1, 3, 'write_internal', 'reversible', $2, $3) ON CONFLICT (workspace_id, autonomy_level, effect_class, reversibility) DO UPDATE SET decision=EXCLUDED.decision`, testWorkspaceID, decision, testUserID)
			if err != nil {
				t.Fatal(err)
			}
			defer testPool.Exec(ctx, `DELETE FROM effect_policy_override WHERE workspace_id=$1 AND autonomy_level=3 AND effect_class='write_internal' AND reversibility='reversible'`, testWorkspaceID)
			for _, tc := range []struct {
				method, target string
				handle         http.HandlerFunc
				body           any
			}{
				{http.MethodPut, "PUT plugin storage", h.PutPluginStorage, map[string]any{"value": "changed"}},
				{http.MethodDelete, "DELETE plugin storage", h.DeletePluginStorage, nil},
			} {
				rec := httptest.NewRecorder()
				tc.handle(rec, pluginActionRequest(tc.method, "/v1/storage", installationID, tc.body, params))
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s status=%d, want 403: %s", tc.method, rec.Code, rec.Body.String())
				}
				var status string
				err := testPool.QueryRow(ctx, `SELECT status FROM effect_event WHERE workspace_id=$1 AND source='plugin_action' AND target=$2 ORDER BY created_at DESC LIMIT 1`, testWorkspaceID, tc.target).Scan(&status)
				if err != nil || status != "blocked" {
					t.Errorf("%s event status=%q err=%v", tc.method, status, err)
				}
				read := httptest.NewRecorder()
				h.GetPluginStorage(read, pluginActionRequest(http.MethodGet, "/v1/storage", installationID, nil, params))
				if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "original") {
					t.Errorf("%s changed storage: %d %s", tc.method, read.Code, read.Body.String())
				}
			}
		})
	}
}
