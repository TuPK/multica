package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/testutil"
)

// A squad leader keeps its request: it splits the request into sub-issues, and
// a run of the leader that moves the request into a step another handler works
// in is refused. Review stays allowed, since a request in review is finished
// work waiting for its reviewer.
func TestSquadLeaderCannotHandRequestToMember(t *testing.T) {
	seedTestCatalog(t)
	wf := createTestWorkflow(t, "Leader holds request "+workflowTestSuffix(), "in_progress", "in_review")
	developer := seededReadyAgentID(t)
	setWorkflowHandoff(t, wf.ID, "in_progress", handToAgent(developer, "Build it.")).Want(http.StatusOK)

	leader := freshLeaderIn(t, testWorkspaceID, "hold leader")
	squad := dbfx.Squad(t, "Leader holds squad "+uuid.NewString(), leader, testutil.Cols{"workspace_id": testWorkspaceID})
	giveSquadWorkflow(t, squad, wf.ID)

	projectID := createWorkflowTestProject(t, "Leader holds project")
	request := dbfx.Issue(t, "leader holds request", testutil.Cols{
		"project_id": projectID, "status": "todo", "assignee_type": "squad", "assignee_id": squad,
	})
	var runtimeID string
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, leader).Scan(&runtimeID)
	taskID := dbfx.Task(t, leader, testutil.Cols{
		"issue_id": request, "runtime_id": runtimeID, "status": "running", "started_at": time.Now(),
	})

	body := agentUpdateIssue(t, request, leader, taskID, map[string]any{"status": "in_progress"}).Want(http.StatusConflict).Map()
	if body["code"] != "squad_request_held" {
		t.Fatalf("refusal = %v", body)
	}
	if status, _, _ := issueStatusAndAssignee(t, request); status != "todo" {
		t.Fatalf("status = %q, the refused move must not apply", status)
	}

	agentUpdateIssue(t, request, leader, taskID, map[string]any{"status": "in_review"}).Want(http.StatusOK)
}
