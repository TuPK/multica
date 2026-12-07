package handler

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// blockedHandbackFixture is a delivery-workflow issue at blocked whose handler (the lead) is the
// assignee, plus a completed run by another agent (QA) that started at `started`.
func blockedHandbackFixture(t *testing.T, name string) (issue, lead, runtimeID string, run *db.AgentTaskQueue) {
	t.Helper()
	seedTestCatalog(t)
	resetDefaultWorkflow(t)
	lead = seededReadyAgentID(t)
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, lead).Scan(&runtimeID)
	var other string
	dbfx.QueryRow(t, `SELECT gen_random_uuid()::text`).Scan(&other)
	projectID := createWorkflowTestProject(t, name+" "+workflowTestSuffix())
	setColumnHandoff(t, projectID, "blocked", map[string]any{
		"handler": map[string]any{"type": "agent", "id": lead}, "instructions": "Route the blocker.",
	}).Want(200)
	issue = dbfx.Issue(t, name, testutil.Cols{
		"project_id": projectID, "status": "blocked", "assignee_type": "agent", "assignee_id": lead,
	})
	started := time.Now()
	run = &db.AgentTaskQueue{
		IssueID:   parseUUID(issue),
		AgentID:   parseUUID(other),
		StartedAt: pgtype.Timestamptz{Time: started, Valid: true},
	}
	return issue, lead, runtimeID, run
}

// A run by another agent ended and the issue is still at blocked with nothing explaining the wait:
// the handler of the blocked step is woken once (the QA push after a person's approval, TUPK-219).
func TestBlockedIssueIsHandedBackToHandlerAfterOtherAgentRun(t *testing.T) {
	issue, _, _, run := blockedHandbackFixture(t, "issue left blocked after approved push")
	before := issueTaskRows(t, issue)
	testHandler.handBackBlockedIssueAfterRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before+1 {
		t.Fatalf("task rows = %d, want %d: the blocked handler must be woken", after, before+1)
	}
	testHandler.handBackBlockedIssueAfterRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before+1 {
		t.Fatalf("task rows = %d, want %d: a second pass must not queue the handler twice", after, before+1)
	}
}

// The handler's own run ending at blocked is not handed back to itself.
func TestBlockedIssueIsNotHandedBackAfterHandlerRun(t *testing.T) {
	issue, lead, _, run := blockedHandbackFixture(t, "issue blocked after handler run")
	run.AgentID = parseUUID(lead)
	before := issueTaskRows(t, issue)
	testHandler.handBackBlockedIssueAfterRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: the handler must not wake itself", after, before)
	}
}

// A handler that already ran after this run began has seen its result.
func TestBlockedIssueIsNotHandedBackWhenHandlerRanSinceRunStarted(t *testing.T) {
	issue, lead, runtimeID, run := blockedHandbackFixture(t, "issue blocked handler already ran")
	run.StartedAt = pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true}
	dbfx.Task(t, lead, testutil.Cols{"issue_id": issue, "runtime_id": runtimeID, "status": "completed"})
	before := issueTaskRows(t, issue)
	testHandler.handBackBlockedIssueAfterRun(context.Background(), run)
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: a handler that ran since must not be woken again", after, before)
	}
}

// An action still waiting for a person keeps the issue parked on purpose.
func TestBlockedIssueWaitingOnPendingDecisionIsNotHandedBack(t *testing.T) {
	issue, lead, _, run := blockedHandbackFixture(t, "issue blocked on approval")
	ctx := context.Background()
	iss, err := testHandler.Queries.GetIssue(ctx, parseUUID(issue))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	if _, err := testHandler.Queries.InsertEffectIntent(ctx, db.InsertEffectIntentParams{
		WorkspaceID: iss.WorkspaceID, AgentID: parseUUID(lead), IssueID: iss.ID,
		Source: connectedapps.SourceDeclared, Target: "github:TuPK/mua_ngon_ecommerce:origin/main",
		EffectClass: connectedapps.EffectShare, Reversibility: connectedapps.ReversibilityIrreversible,
		Call: []byte(`{}`), CallSha256: "handback-test", Preview: []byte(`{}`), Rationale: "",
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}, BatchKey: "handback-test",
	}); err != nil {
		t.Fatalf("insert pending intent: %v", err)
	}
	before := issueTaskRows(t, issue)
	testHandler.handBackBlockedIssueAfterRun(ctx, run)
	if after := issueTaskRows(t, issue); after != before {
		t.Fatalf("task rows = %d, want %d: a pending decision must keep the issue parked", after, before)
	}
}
