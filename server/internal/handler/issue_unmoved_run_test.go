package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// unmovedRunFixture is a delivery-workflow issue in progress for an agent, with a
// completed run that started at `started`. The run started in runStep.
func unmovedRunFixture(t *testing.T, name, runStep string) (issue, agent string, run *db.AgentTaskQueue) {
	t.Helper()
	seedTestCatalog(t)
	resetDefaultWorkflow(t)
	agent = seededReadyAgentID(t)
	var runtimeID string
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, agent).Scan(&runtimeID)
	projectID := deliveryProject(t, name+" "+workflowTestSuffix(), agent)
	started := time.Now()
	issue = dbfx.Issue(t, name, testutil.Cols{
		"project_id": projectID, "status": "in_progress", "assignee_type": "agent", "assignee_id": agent,
	})
	dbfx.Task(t, agent, testutil.Cols{
		"issue_id": issue, "runtime_id": runtimeID, "status": "completed", "started_at": started,
	})
	run = &db.AgentTaskQueue{
		IssueID:      parseUUID(issue),
		AgentID:      parseUUID(agent),
		StartedAt:    pgtype.Timestamptz{Time: started, Valid: true},
		WorkflowStep: pgtype.Text{String: runStep, Valid: true},
	}
	return issue, agent, run
}

func issueTaskRows(t *testing.T, issue string) int {
	t.Helper()
	var n int
	dbfx.QueryRow(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1`, issue).Scan(&n)
	return n
}

// A run that ended in the step it started in left the issue unmoved: the assignee is
// queued again with the brief to change approach.
func TestUnmovedWorkflowRunRequeuesAssignee(t *testing.T) {
	issue, _, run := unmovedRunFixture(t, "story the run left in progress", "in_progress")
	before := issueTaskRows(t, issue)
	testHandler.reconcileUnmovedWorkflowRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before+1 {
		t.Fatalf("task rows = %d, want %d: an unmoved run must queue the assignee once more", after, before+1)
	}
}

// A run bound to an earlier step did not hand the issue off either: someone else put it
// in progress while the run was queued. A run that moves the issue itself has its step
// advanced with it, so a mismatch never means "this run moved it".
func TestRunBoundToEarlierStepIsRequeued(t *testing.T) {
	issue, _, run := unmovedRunFixture(t, "story moved while the run was queued", "todo")
	before := issueTaskRows(t, issue)
	testHandler.reconcileUnmovedWorkflowRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before+1 {
		t.Fatalf("task rows = %d, want %d: the assignee must be queued once more", after, before+1)
	}
}

// Re-running without limit never ends. After maxUnmovedReruns the issue is blocked
// with a report instead.
func TestUnmovedRunBlocksTheIssueAfterTheLimit(t *testing.T) {
	issue, agent, run := unmovedRunFixture(t, "story that never moves", "in_progress")
	var runtimeID string
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, agent).Scan(&runtimeID)
	for range maxUnmovedReruns {
		dbfx.Task(t, agent, testutil.Cols{
			"issue_id": issue, "runtime_id": runtimeID, "status": "completed", "handoff_note": unmovedRunBrief,
		})
	}
	before := issueTaskRows(t, issue)
	testHandler.reconcileUnmovedWorkflowRun(context.Background(), run)
	if status, _, _ := issueStatusAndAssignee(t, issue); status != "blocked" {
		t.Fatalf("status = %q, want blocked", status)
	}
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: no further re-run once blocked", after, before)
	}
	var reports int
	dbfx.QueryRow(t, `SELECT count(*) FROM comment WHERE issue_id = $1 AND content LIKE 'BLOCKED%'`, issue).Scan(&reports)
	if reports != 1 {
		t.Fatalf("blocker reports = %d, want 1", reports)
	}
}

// A run queued before the issue reached the step it will work follows the issue there,
// so it can move that step and is not told that someone moved the issue under it.
func TestQueuedRunFollowsTheIssueIntoItsStep(t *testing.T) {
	seedTestCatalog(t)
	resetDefaultWorkflow(t)
	agent := seededReadyAgentID(t)
	var runtimeID string
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, agent).Scan(&runtimeID)
	projectID := deliveryProject(t, "rebind "+workflowTestSuffix(), agent)
	issue := dbfx.Issue(t, "assigned before it was started", testutil.Cols{
		"project_id": projectID, "status": "todo", "assignee_type": "agent", "assignee_id": agent,
	})
	task := dbfx.Task(t, agent, testutil.Cols{
		"issue_id": issue, "runtime_id": runtimeID, "status": "dispatched", "workflow_step": "todo",
	})
	updateIssueForTest(t, issue, map[string]any{"status": "in_progress"}).Want(http.StatusOK)
	if step := taskWorkflowStep(t, task); step != "in_progress" {
		t.Fatalf("workflow_step = %q, want in_progress", step)
	}
}

// An issue whose current step has no agent handler may stay in progress on purpose,
// so an unmoved run on it is not re-run.
func TestUnmovedRunWithoutHandlerStepIsNotRequeued(t *testing.T) {
	seedTestCatalog(t)
	resetDefaultWorkflow(t)
	agent := seededReadyAgentID(t)
	var runtimeID string
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, agent).Scan(&runtimeID)
	started := time.Now()
	issue := dbfx.Issue(t, "plain issue left in progress", testutil.Cols{
		"status": "in_progress", "assignee_type": "agent", "assignee_id": agent,
	})
	run := &db.AgentTaskQueue{IssueID: parseUUID(issue), AgentID: parseUUID(agent), StartedAt: pgtype.Timestamptz{Time: started, Valid: true}}
	before := issueTaskRows(t, issue)
	testHandler.reconcileUnmovedWorkflowRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: an issue with no handler step must not be re-run", after, before)
	}
}

// A run that ends while an action on the issue waits for a person's decision is not
// re-run: the re-run declares the same action again and ends the same way, every few
// seconds, until someone decides (TUPK-158).
func TestUnmovedRunWaitingOnPendingDecisionIsNotRequeued(t *testing.T) {
	issue, agent, run := unmovedRunFixture(t, "story waiting on an approval", "in_progress")
	ctx := context.Background()
	iss, err := testHandler.Queries.GetIssue(ctx, parseUUID(issue))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	if _, err := testHandler.Queries.InsertEffectIntent(ctx, db.InsertEffectIntentParams{
		WorkspaceID: iss.WorkspaceID, AgentID: parseUUID(agent), IssueID: iss.ID,
		Source: connectedapps.SourceDeclared, Target: "github:TuPK/mua_ngon_ecommerce:origin/main",
		EffectClass: connectedapps.EffectShare, Reversibility: connectedapps.ReversibilityIrreversible,
		Call: []byte(`{}`), CallSha256: "unmoved-run-test", Preview: []byte(`{}`), Rationale: "",
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}, BatchKey: "unmoved-run-test",
	}); err != nil {
		t.Fatalf("insert pending intent: %v", err)
	}
	before := issueTaskRows(t, issue)
	testHandler.reconcileUnmovedWorkflowRun(ctx, run)
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: a run waiting on a pending decision must not be re-run", after, before)
	}
}

// A run that ends while an action on the issue was declined is not re-run either: the
// declined action is the person's conclusion, and the agent must wait for their next word.
func TestUnmovedRunAfterDeclinedDecisionIsNotRequeued(t *testing.T) {
	issue, agent, run := unmovedRunFixture(t, "story after a declined action", "in_progress")
	ctx := context.Background()
	iss, err := testHandler.Queries.GetIssue(ctx, parseUUID(issue))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO effect_intent (workspace_id, agent_id, issue_id, source, target,
		effect_class, reversibility, call, call_sha256, preview, rationale, expires_at, batch_key, state)
		VALUES ($1, $2, $3, 'declared', 'github:TuPK/mua_ngon_ecommerce:origin/main', 'share', 'irreversible',
		'{}', 'unmoved-declined-test', '{}', '', now() + interval '1 hour', 'unmoved-declined-test', 'rejected')`,
		iss.WorkspaceID, parseUUID(agent), iss.ID); err != nil {
		t.Fatalf("insert declined intent: %v", err)
	}
	before := issueTaskRows(t, issue)
	testHandler.reconcileUnmovedWorkflowRun(ctx, run)
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: a run after a declined action must not be re-run", after, before)
	}
}
