package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5/pgtype"
)

// TestApprovedIntentWakeSurvivesReassignment: an approval must reach the agent that declared
// the action even when the issue has since been handed to another assignee. The wake run is
// not a workflow handoff, so the stale-handoff check must not cancel it.
func TestApprovedIntentWakeSurvivesReassignment(t *testing.T) {
	clearAppsFixtureIssues()
	f, intents := intentFixture(t)
	// Production wires the task service in; without it an approval wakes no agent.
	intents.Tasks = testHandler.TaskService
	f.h.FeatureFlags = effectFlagsOn()
	f.h.durable.Effects = &service.EffectService{Queries: testHandler.Queries, Flags: effectFlagsOn()}
	ctx := context.Background()

	w := httptest.NewRecorder()
	f.h.DeclareEffect(w, effectAPIRequest(t, http.MethodPost, "/api/effects/declare", testUserID, f.taskID, map[string]any{
		"class": connectedapps.EffectShare, "target": "github:TuPK/mua_ngon_ecommerce:main",
		"summary": "Fast-forward origin/main to 4347f36", "ref": "4347f36",
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("declare: %d %s", w.Code, w.Body.String())
	}
	var out DeclareEffectResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.IntentID == nil {
		t.Fatalf("declare returned no intent: %+v", out)
	}
	intentID := *out.IntentID

	// The issue is in a project and sits on a squad whose workflow is not Default, and the squad's run is not the
	// one that declared the action. This is the production shape: a workflow handoff is
	// checked against the assignee, and a decision run is not a handoff.
	wf := createTestWorkflow(t, fmt.Sprintf("intent wake %d", testSeq.Add(1)), "todo")
	squad := createSquadIn(t, testWorkspaceID, fmt.Sprintf("intent-wake-squad-%d", testSeq.Add(1)))
	dbfx.Exec(t, `UPDATE squad SET active_workflow_id = $2 WHERE id = $1`, squad.ID, wf.ID)
	project := createWorkflowTestProject(t, "intent wake project")
	dbfx.Exec(t, `UPDATE issue SET project_id = $2, assignee_type = 'squad', assignee_id = $3, status = 'todo' WHERE id = $1`, f.issueID, project, squad.ID)

	if _, err := f.h.durable.Intents.ApproveAsPerson(ctx, parseUUID(testWorkspaceID), parseUUID(testUserID), parseUUID(intentID), nil, ""); err != nil {
		t.Fatalf("approve: %v", err)
	}

	var taskID string
	if err := testPool.QueryRow(ctx, `SELECT id FROM agent_task_queue WHERE trigger_evidence_ref_id = $1 ORDER BY created_at DESC LIMIT 1`, intentID).Scan(&taskID); err != nil {
		t.Fatalf("the approval queued no decision run: %v", err)
	}
	task, err := testHandler.Queries.GetAgentTask(ctx, parseUUID(taskID))
	if err != nil {
		t.Fatalf("load decision run: %v", err)
	}
	issue, err := testHandler.Queries.GetIssue(ctx, parseUUID(f.issueID))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	if f.h.handoffRunStale(ctx, issue, &task, false) {
		t.Fatalf("the decision run of an approved intent was treated as a stale handoff and would be cancelled")
	}

	// The daemon's claim is what starts the run. The approved run must be handed out, not
	// cancelled as workflow_step_left.
	// The fixture task still holds the agent's slot; the agent takes the decision run next.
	dbfx.Exec(t, `UPDATE agent_task_queue SET status = 'completed' WHERE agent_id = $1 AND id <> $2 AND status IN ('dispatched', 'running')`, task.AgentID, taskID)
	code, claimed, body := claimTaskForTest(t, uuidToString(task.RuntimeID))
	if code != http.StatusOK || claimed == nil || claimed.ID != taskID {
		t.Fatalf("claim: status %d, claimed %+v, body %s; want the approved decision run %s", code, claimed, body, taskID)
	}
}

// TestIsDecisionRun: only runs that resume an agent on a person's decision are exempt from the
// stale-handoff check. A handoff run keeps its check.
func TestIsDecisionRun(t *testing.T) {
	cases := []struct {
		name string
		kind string
		want bool
	}{
		{"intent decision", service.TriggerEvidenceIntentDecision, true},
		{"app decision", service.TriggerEvidenceAppDecision, true},
		{"workflow handoff", "", false},
		{"issue wakeup", "issue_wakeup", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := db.AgentTaskQueue{}
			if tc.kind != "" {
				task.TriggerEvidenceKind = pgtype.Text{String: tc.kind, Valid: true}
			}
			if got := isDecisionRun(&task); got != tc.want {
				t.Fatalf("isDecisionRun(%q) = %v, want %v", tc.kind, got, tc.want)
			}
		})
	}
}
