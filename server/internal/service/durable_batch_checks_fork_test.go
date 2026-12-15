package service

import (
	"context"
	"testing"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// batchChecksFixture is a done issue with one agent-judgment criterion whose outcome is
// sampled, with the batch-checks flag set as the test needs. It returns the issue id and the
// verification service, which shares the flag provider with the outcome service.
func batchChecksFixture(t *testing.T, batchOn bool) (principalFixture, string, *VerificationService) {
	t.Helper()
	f, _ := companyWorkspace(t)
	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.DurableOutcomes, featureflag.Rule{Default: true})
	provider.Set(featureflags.DurableBatchChecks, featureflag.Rule{Default: batchOn})
	flags := featureflag.NewService(provider)
	outcomes := &OutcomeService{Queries: f.q, TxStarter: f.Pool, Flags: flags}
	vs := &VerificationService{Queries: f.q, TxStarter: f.Pool, Flags: flags}

	issue := outcomeIssue(t, f, "todo")
	criterion := f.Insert(t, "acceptance_criterion", testutil.Cols{
		"workspace_id": f.WorkspaceID, "issue_id": issue, "position": 0, "text": "The page loads quickly",
		"check_kind": "agent_judgment", "check_spec": testutil.Raw(`'{"rubric":"Judge the page load"}'::jsonb`),
		"source": "member", "created_by_type": "member", "created_by_id": f.UserID,
	})
	f.Cleanup(t, `DELETE FROM outcome_verification WHERE outcome_id IN (SELECT id FROM work_outcome WHERE issue_id = $1)`, issue)
	f.Cleanup(t, `DELETE FROM acceptance_criterion WHERE id = $1`, criterion)
	f.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, issue)
	runOutcomeJob(t, outcomes)
	f.Exec(t, `UPDATE work_outcome SET sampled = true WHERE issue_id = $1`, issue)
	return f, issue, vs
}

// TestBatchFlagOnEnqueuesNoVerifierAtDone: with batch checks on, reaching done starts no
// verification task and writes no check for the agent criterion.
func TestBatchFlagOnEnqueuesNoVerifierAtDone(t *testing.T) {
	f, issue, vs := batchChecksFixture(t, true)
	ctx := context.Background()

	if _, err := vs.ScheduleChecks(ctx); err != nil {
		t.Fatalf("schedule checks: %v", err)
	}
	if n := f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND context->>'durable_kind' = 'verification'`, issue); n != 0 {
		t.Fatalf("verification tasks on the issue = %d, want 0 with batch checks on", n)
	}
	if n := f.Count(t, `SELECT count(*) FROM outcome_verification ov JOIN work_outcome wo ON wo.id = ov.outcome_id WHERE wo.issue_id = $1`, issue); n != 0 {
		t.Fatalf("check rows = %d, want 0 with batch checks on", n)
	}
}

// TestBatchFlagOffKeepsCurrentVerifierPath: with the flag off, the same issue reaches the
// agent-check path at done. The fixture has no verifier to hand the check to, so that path
// records the criterion as unable.
func TestBatchFlagOffKeepsCurrentVerifierPath(t *testing.T) {
	f, issue, vs := batchChecksFixture(t, false)
	ctx := context.Background()

	if _, err := vs.ScheduleChecks(ctx); err != nil {
		t.Fatalf("schedule checks: %v", err)
	}
	tasks := f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND context->>'durable_kind' = 'verification'`, issue)
	rows := f.Count(t, `SELECT count(*) FROM outcome_verification ov JOIN work_outcome wo ON wo.id = ov.outcome_id WHERE wo.issue_id = $1`, issue)
	if tasks+rows == 0 {
		t.Fatal("flag off: the agent criterion reached no verifier task and no check row")
	}
}
