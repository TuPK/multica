package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// TestBugFixLessonOnlyFromAnAgentForAnIssueOfTheWorkspace: a member is refused; an agent must give both
// answers; the issue must be in the workspace; and the lesson needs the knowledge base to be enabled.
func TestBugFixLessonOnlyFromAnAgentForAnIssueOfTheWorkspace(t *testing.T) {
	o := newOutcomeFixture(t)
	own := o.wsfx.Task(t, o.doer, testutil.Cols{"issue_id": o.issue, "status": "running", "runtime_id": o.runtime})
	const path = "/api/lessons/bug-fix"
	full := map[string]any{"issue_id": o.issue, "root_cause": "randomUUID is missing over plain HTTP", "what_to_do_instead": "Fall back to a UUID helper"}

	req := companyReq(o.fx.Member, o.fx.ID, http.MethodPost, path, full)
	wantOutcomeCode(t, testutil.Call(t, testHandler.RecordBugFixLesson, req), http.StatusForbidden, "not_agent")

	blank := map[string]any{"issue_id": o.issue, "root_cause": "   ", "what_to_do_instead": "Fall back to a UUID helper"}
	req = agentReq(t, o.fx.ID, o.fx.Owner, o.doer, own, http.MethodPost, path, blank)
	wantOutcomeCode(t, testutil.Call(t, testHandler.RecordBugFixLesson, req), http.StatusBadRequest, "lesson_invalid")

	unknown := map[string]any{"issue_id": util.UUIDToString(dbid.NewV7()), "root_cause": "x", "what_to_do_instead": "y"}
	req = agentReq(t, o.fx.ID, o.fx.Owner, o.doer, own, http.MethodPost, path, unknown)
	testutil.Call(t, testHandler.RecordBugFixLesson, req).Want(http.StatusNotFound)

	req = agentReq(t, o.fx.ID, o.fx.Owner, o.doer, own, http.MethodPost, path, full)
	wantOutcomeCode(t, testutil.Call(t, testHandler.RecordBugFixLesson, req), http.StatusConflict, "knowledge_not_ready")
}
