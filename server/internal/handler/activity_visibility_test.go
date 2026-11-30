package handler

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/internal/testutil"
)

// GetAssigneeFrequency answers an empty list for every caller (MUL-9724), so
// neither the hidden project's issues nor the visible ones feed it.

func TestAssigneeFrequencyOmitsHiddenIssues(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	f := newRestrictedFixture(t)
	// A target no other test uses, so the assertions read only this fixture.
	target := uuid.NewString()

	for _, actor := range []string{f.outsiderID, f.granteeID} {
		for _, project := range []string{f.restrictedProjectID, f.workspaceProjectID} {
			dbfx.Issue(t, "freq created "+uuid.NewString()[:8], testutil.Cols{
				"project_id": project, "creator_id": actor,
				"assignee_type": "member", "assignee_id": target,
			})
			assigned := dbfx.Issue(t, "freq assigned "+uuid.NewString()[:8], testutil.Cols{"project_id": project})
			dbfx.Insert(t, "activity_log", testutil.Cols{
				"workspace_id": testWorkspaceID, "issue_id": assigned,
				"actor_type": "member", "actor_id": actor, "action": "assignee_changed",
				"details": testutil.Raw(`'{"to_type":"member","to_id":"` + target + `"}'::jsonb`),
			})
		}
	}

	for _, userID := range []string{f.outsiderID, f.granteeID} {
		var out []AssigneeFrequencyEntry
		testutil.Call(t, testHandler.GetAssigneeFrequency, requestAs(userID, "GET", "/api/assignee-frequency", nil)).
			Want(http.StatusOK).JSON(&out)
		if len(out) != 0 {
			t.Fatalf("frequency for %s = %+v, want an empty list", userID, out)
		}
	}
}
