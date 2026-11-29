package handler

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestEffectDeletedIssueVisibilityAndUndo(t *testing.T) {
	p := newPrivateProjectFixture(t)
	f := effectsOnFixture(t)
	task := dbfx.Task(t, f.agentID, testutil.Cols{"runtime_id": testRuntimeID, "issue_id": p.secretIssue})
	id := dbfx.Insert(t, "effect_event", testutil.Cols{
		"workspace_id": testWorkspaceID, "task_id": task, "agent_id": f.agentID, "member_id": p.insider,
		"source": "declared", "target": p.marker, "effect_class": "write", "reversibility": "reversible",
		"decision": "allow", "status": "declared", "summary": p.marker,
	})
	dbfx.Exec(t, `DELETE FROM issue WHERE id = $1 AND workspace_id = $2`, p.secretIssue, testWorkspaceID)
	for _, tc := range []struct {
		name, user string
		visible    bool
		undoStatus int
	}{
		{"member", p.outsider, false, http.StatusNotFound},
		{"actor", p.insider, false, http.StatusConflict},
		{"owner", testUserID, true, http.StatusConflict},
		{"admin", p.outsideAdmin, true, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out struct {
				Effects []EffectResponse `json:"effects"`
			}
			req := effectAPIRequest(t, http.MethodGet, "/api/effects?agent_id="+f.agentID, tc.user, "", nil)
			testutil.Call(t, f.h.ListEffects, req).Want(http.StatusOK).JSON(&out)
			found := false
			for _, ev := range out.Effects {
				if ev.ID == id {
					found = true
				}
			}
			if found != tc.visible {
				t.Fatalf("effect visible = %v, want %v", found, tc.visible)
			}
			testutil.Call(t, f.h.UndoEffect, effectUndoRequest(t, id, tc.user)).Want(tc.undoStatus)
		})
	}
}

func TestListEffectsCursorIncludesEqualTimestamps(t *testing.T) {
	f := newPrivateProjectFixture(t)
	agent := dbfx.Agent(t, f.marker+" pagination", testRuntimeID, testutil.Cols{"owner_id": testUserID})
	timestamp := time.Now().UTC().Truncate(time.Microsecond)
	expected := map[string]bool{}
	for i := 0; i < 3; i++ {
		id := dbfx.Insert(t, "effect_event", testutil.Cols{
			"workspace_id": testWorkspaceID, "agent_id": agent, "source": "declared", "target": f.marker,
			"effect_class": "write", "reversibility": "reversible", "decision": "allow", "status": "declared",
			"summary": f.marker, "created_at": timestamp,
		})
		expected[id] = true
	}
	path := "/api/effects?agent_id=" + agent + "&limit=2"
	seen := map[string]bool{}
	for page := 0; page < 2; page++ {
		var out struct {
			Effects    []EffectResponse `json:"effects"`
			NextCursor string           `json:"next_cursor"`
		}
		testutil.Call(t, testHandler.ListEffects, effectAPIRequest(t, http.MethodGet, path, testUserID, "", nil)).Want(http.StatusOK).JSON(&out)
		if page == 0 && (len(out.Effects) != 2 || out.NextCursor == "") {
			t.Fatalf("first page = %+v", out)
		}
		for _, ev := range out.Effects {
			if !expected[ev.ID] || seen[ev.ID] {
				t.Fatalf("unexpected or repeated effect %s", ev.ID)
			}
			seen[ev.ID] = true
		}
		path = "/api/effects?agent_id=" + agent + "&limit=2&before=" + url.QueryEscape(out.NextCursor)
	}
	if len(seen) != 3 {
		t.Fatalf("received %d effects, want 3", len(seen))
	}
	// A legacy timestamp keeps its previous exclusive boundary.
	var legacy struct {
		Effects []EffectResponse `json:"effects"`
	}
	path = "/api/effects?agent_id=" + agent + "&before=" + url.QueryEscape(timestamp.Format(time.RFC3339Nano))
	testutil.Call(t, testHandler.ListEffects, effectAPIRequest(t, http.MethodGet, path, testUserID, "", nil)).Want(http.StatusOK).JSON(&legacy)
	if len(legacy.Effects) != 0 {
		t.Fatalf("legacy cursor returned %+v", legacy.Effects)
	}
}
