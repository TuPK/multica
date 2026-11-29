package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestListEffectsRespectsProjectVisibilityBeforeLimit(t *testing.T) {
	f := newPrivateProjectFixture(t)
	agent := dbfx.Agent(t, f.marker+" agent", testRuntimeID, testutil.Cols{"owner_id": testUserID})
	secretTask := dbfx.Task(t, agent, testutil.Cols{
		"runtime_id": testRuntimeID, "issue_id": f.secretIssue,
		"originator_user_id": f.outsider, "accountable_user_id": f.outsider,
	})
	publicTask := dbfx.Task(t, agent, testutil.Cols{"runtime_id": testRuntimeID, "issue_id": f.publicIssue})
	insert := func(task string, created time.Time) string {
		return dbfx.Insert(t, "effect_event", testutil.Cols{
			"workspace_id": testWorkspaceID, "task_id": task, "agent_id": agent,
			"source": "declared", "target": f.marker, "effect_class": "write",
			"reversibility": "reversible", "decision": "allow", "status": "declared",
			"summary": f.marker, "created_at": created,
		})
	}
	now := time.Now()
	public := insert(publicTask, now.Add(-time.Minute))
	secret := insert(secretTask, now)

	for _, tc := range []struct {
		name, user, want string
		agentRun         bool
	}{
		{"outsider", f.outsider, public, false},
		{"owner in project", testUserID, secret, false},
		{"agent bounded by outsider originator", testUserID, public, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := effectAPIRequest(t, http.MethodGet, "/api/effects?agent_id="+agent+"&limit=1", tc.user, "", nil)
			if tc.agentRun {
				req.Header.Set("X-Actor-Source", "task_token")
				req.Header.Set("X-Agent-ID", agent)
				req.Header.Set("X-Task-ID", secretTask)
			}
			var out struct {
				Effects []EffectResponse `json:"effects"`
			}
			testutil.Call(t, testHandler.ListEffects, req).Want(http.StatusOK).JSON(&out)
			if len(out.Effects) != 1 || out.Effects[0].ID != tc.want {
				t.Fatalf("effects = %+v, want only %s", out.Effects, tc.want)
			}
		})
	}
}
