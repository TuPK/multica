package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// Stop cancels a project's active run and records it; Start re-runs it from
// that run's session and clears the record.
func TestProjectStopAndStartRunsResumeStoppedRun(t *testing.T) {
	projectID := dbfx.Project(t, "stop and start", testutil.Cols{"status": "in_progress"})
	agentID := dbfx.Agent(t, "project runner", testRuntimeID)
	issueID := dbfx.Issue(t, "running issue", testutil.Cols{
		"project_id":    projectID,
		"status":        "in_progress",
		"assignee_type": "agent",
		"assignee_id":   agentID,
	})
	taskID := dbfx.Task(t, agentID, testutil.Cols{
		"issue_id":   issueID,
		"status":     "running",
		"runtime_id": testRuntimeID,
		"session_id": "session-before-stop",
	})

	setStatus := func(status string) {
		t.Helper()
		req := withURLParam(newRequest("PUT", "/api/projects/"+projectID, map[string]any{
			"status": status,
		}), "id", projectID)
		rec := httptest.NewRecorder()
		testHandler.UpdateProject(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %q: expected 200, got %d: %s", status, rec.Code, rec.Body.String())
		}
	}
	ctx := context.Background()

	setStatus("paused")
	var taskStatus string
	if err := testPool.QueryRow(ctx, `SELECT status FROM agent_task_queue WHERE id = $1`, taskID).Scan(&taskStatus); err != nil {
		t.Fatalf("load stopped task: %v", err)
	}
	if taskStatus != "cancelled" {
		t.Fatalf("stop: expected the running task cancelled, got %q", taskStatus)
	}
	var recorded []string
	if err := testPool.QueryRow(ctx, `SELECT COALESCE(array_agg(x::text), '{}') FROM unnest((SELECT resume_task_ids FROM project WHERE id = $1)) AS x`, projectID).Scan(&recorded); err != nil {
		t.Fatalf("load recorded runs: %v", err)
	}
	if len(recorded) != 1 || recorded[0] != taskID {
		t.Fatalf("stop: expected resume record [%s], got %v", taskID, recorded)
	}

	setStatus("in_progress")
	var resumed int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM agent_task_queue
		WHERE issue_id = $1 AND status = 'queued' AND rerun_of_task_id = $2`, issueID, taskID).Scan(&resumed); err != nil {
		t.Fatalf("count resumed runs: %v", err)
	}
	if resumed == 0 {
		t.Fatalf("start: expected a queued run rerun from %s", taskID)
	}
	var remaining int
	if err := testPool.QueryRow(ctx, `SELECT cardinality(resume_task_ids) FROM project WHERE id = $1`, projectID).Scan(&remaining); err != nil {
		t.Fatalf("load resume record: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("start: expected the resume record cleared, got %d", remaining)
	}
}
