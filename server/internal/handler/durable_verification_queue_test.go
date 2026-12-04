package handler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
)

// A durable verification check is a task on a finished issue. It must never hold
// a queued issue back, never take the agent's slot, and never queue behind another
// check. These tests pin each of those.

const verificationContext = `{"durable_kind":"verification","outcome_id":"00000000-0000-0000-0000-000000000001"}`

func TestVerificationCheckNeverHoldsAQueuedIssue(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ws := testWorkspaceID
	leader := seededReadyAgentID(t)
	var runtimeID string
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, leader).Scan(&runtimeID)

	project := dbfx.Project(t, "verification project "+suffix, testutil.Cols{"workspace_id": ws})
	room := dbfx.Squad(t, "verification room "+suffix, leader, testutil.Cols{"workspace_id": ws})

	// A finished issue of the room whose check is still queued: the room is free.
	finished := dbfx.Issue(t, "finished with a queued check "+suffix, testutil.Cols{
		"status": "done", "project_id": project, "assignee_type": "squad", "assignee_id": room,
	})
	dbfx.Task(t, leader, testutil.Cols{
		"issue_id": finished, "runtime_id": runtimeID, "status": "queued", "context": verificationContext,
	})
	inRoom := queueIssueIn(t, "queued in the room "+suffix, project, "squad", room)

	// A predecessor whose only live run is a check: the successor does not wait for it.
	predecessor := dbfx.Issue(t, "predecessor with a running check "+suffix, testutil.Cols{
		"status": "done", "project_id": project,
	})
	dbfx.Task(t, leader, testutil.Cols{
		"issue_id": predecessor, "runtime_id": runtimeID, "status": "running",
		"started_at": time.Now(), "context": verificationContext,
	})
	successor := dbfx.Issue(t, "successor of a checked issue "+suffix, testutil.Cols{
		"status": "backlog", "project_id": project,
	})
	setRunQueue(t, successor, predecessor)

	if _, err := testHandler.PromoteQueuedIssues(context.Background(), parseUUID(ws), false); err != nil {
		t.Fatalf("PromoteQueuedIssues: %v", err)
	}
	if got := queuedIssueStatus(t, inRoom); got != "todo" {
		t.Fatalf("queued issue of a room whose only queued work is a check = %q, want todo", got)
	}
	if got := queuedIssueStatus(t, successor); got != "todo" {
		t.Fatalf("successor of a finished issue with a running check = %q, want todo", got)
	}
}

func TestVerificationCheckDoesNotTakeTheAgentSlot(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := dbfx.Runtime(t, "verification slot runtime "+fmt.Sprint(time.Now().UnixNano()))
	agentID := dbfx.Agent(t, "verification slot agent "+fmt.Sprint(time.Now().UnixNano()), runtimeID)
	ctx := context.Background()

	dbfx.Task(t, agentID, testutil.Cols{
		"runtime_id": runtimeID, "status": "running", "started_at": time.Now(), "context": verificationContext,
	})
	if n, err := testHandler.Queries.CountRunningTasks(ctx, parseUUID(agentID)); err != nil || n != 0 {
		t.Fatalf("running checks count against the slot: n=%d err=%v, want 0", n, err)
	}

	dbfx.Task(t, agentID, testutil.Cols{
		"runtime_id": runtimeID, "status": "running", "started_at": time.Now(),
	})
	if n, err := testHandler.Queries.CountRunningTasks(ctx, parseUUID(agentID)); err != nil || n != 1 {
		t.Fatalf("running routine work count = %d (err %v), want 1", n, err)
	}
}
