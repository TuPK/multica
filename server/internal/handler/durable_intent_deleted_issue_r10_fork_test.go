package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestIntentDeletedIssueVisibilityAndDecision(t *testing.T) {
	f, _ := intentFixture(t)
	p := newPrivateProjectFixture(t)
	id := dbfx.Insert(t, "effect_intent", testutil.Cols{
		"workspace_id": testWorkspaceID, "task_id": f.taskID, "issue_id": p.secretIssue,
		"source": "declared", "target": p.marker, "effect_class": "write", "reversibility": "reversible",
		"call": testutil.Raw(`'{}'::jsonb`), "call_sha256": "hash", "preview": testutil.Raw(`'{}'::jsonb`),
		"rationale": "private rationale", "expires_at": time.Now().Add(time.Hour),
	})
	dbfx.Insert(t, "effect_event", testutil.Cols{
		"workspace_id": testWorkspaceID, "task_id": f.taskID, "intent_id": id, "member_id": p.insider,
		"source": "declared", "target": p.marker, "effect_class": "write", "reversibility": "reversible",
		"decision": "rehearse", "status": "awaiting", "summary": p.marker,
	})
	dbfx.Exec(t, `DELETE FROM issue WHERE id = $1 AND workspace_id = $2`, p.secretIssue, testWorkspaceID)
	for _, tc := range []struct {
		name, user string
		visible    bool
	}{
		{"outsider", p.outsider, false}, {"actor", p.insider, false},
		{"owner", testUserID, true}, {"admin", p.outsideAdmin, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out struct {
				Intents []IntentResponse `json:"intents"`
			}
			testutil.Call(t, f.h.ListIntents, effectAPIRequest(t, http.MethodGet, "/api/intents?limit=100", tc.user, "", nil)).Want(http.StatusOK).JSON(&out)
			found := false
			for _, it := range out.Intents {
				if it.ID == id {
					found = true
				}
			}
			if found != tc.visible {
				t.Fatalf("intent visible = %v, want %v", found, tc.visible)
			}
		})
	}
	for _, action := range []string{"approve", "reject"} {
		path := "/api/intents/" + id + "/" + action
		req := testutil.WithURLParams(intentRequest(t, path, p.insider, `{"note":"declined"}`), "id", id)
		if action == "approve" {
			testutil.Call(t, f.h.ApproveIntent, req).Want(http.StatusNotFound)
		} else {
			testutil.Call(t, f.h.RejectIntent, req).Want(http.StatusNotFound)
		}
	}
	var batch struct {
		Results []struct {
			Status int `json:"status"`
		} `json:"results"`
	}
	testutil.Call(t, f.h.ApproveIntentBatch, intentRequest(t, "/api/intents/approve-batch", p.insider, `{"ids":["`+id+`"]}`)).Want(http.StatusOK).JSON(&batch)
	if len(batch.Results) != 1 || batch.Results[0].Status != http.StatusNotFound {
		t.Fatalf("batch results = %+v", batch.Results)
	}
	path := "/api/intents/" + id + "/reject"
	testutil.Call(t, f.h.RejectIntent, testutil.WithURLParams(intentRequest(t, path, testUserID, `{"note":"declined"}`), "id", id)).Want(http.StatusOK)
}
