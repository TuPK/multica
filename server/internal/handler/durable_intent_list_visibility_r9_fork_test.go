package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestListIntentsFiltersHiddenProjectsBeforeLimit(t *testing.T) {
	f, _ := intentFixture(t)
	pf := newPrivateProjectFixture(t)
	insert := func(issue string, created time.Time) string {
		return dbfx.Insert(t, "effect_intent", testutil.Cols{
			"workspace_id": testWorkspaceID, "task_id": f.taskID, "issue_id": issue,
			"source": "declared", "target": pf.marker, "effect_class": "write", "reversibility": "reversible",
			"call": testutil.Raw(`'{}'::jsonb`), "call_sha256": "hash", "preview": testutil.Raw(`'{}'::jsonb`),
			"expires_at": time.Now().Add(time.Hour), "created_at": created,
		})
	}
	now := time.Now()
	visible := insert(pf.publicIssue, now.Add(time.Hour))
	for i := 0; i < 60; i++ {
		insert(pf.secretIssue, now.Add(2*time.Hour+time.Duration(i)*time.Second))
	}
	req := effectAPIRequest(t, http.MethodGet, "/api/intents?state=pending", pf.outsider, "", nil)
	var out struct {
		Intents []IntentResponse `json:"intents"`
	}
	testutil.Call(t, f.h.ListIntents, req).Want(http.StatusOK).JSON(&out)
	for _, it := range out.Intents {
		if it.ID == visible {
			return
		}
	}
	t.Fatalf("visible intent %s missing from %+v", visible, out.Intents)
}
