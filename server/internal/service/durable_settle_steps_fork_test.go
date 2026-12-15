package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/google/uuid"
)

// settleStepFixture is batchChecksFixture with the work step verdicts the test puts in, then
// settled. It returns the outcome's verdict and fail cause.
func settleStepFixture(t *testing.T, batchOn bool, stepVerdicts ...string) (verdict, failCause string) {
	t.Helper()
	f, issue, vs := batchChecksFixture(t, batchOn)
	ctx := context.Background()
	for _, sv := range stepVerdicts {
		id := f.Insert(t, "work_step", testutil.Cols{
			"id": uuid.NewString(), "workspace_id": f.WorkspaceID, "issue_id": issue,
			"task_id": uuid.NewString(), "agent_id": uuid.NewString(), "stage": "developer",
			"kind": "work", "verdict": sv, "completed_at": testutil.Raw("now()"),
		})
		f.Cleanup(t, `DELETE FROM work_step WHERE id = $1`, id)
	}
	outcomes := &OutcomeService{Queries: f.q, TxStarter: f.Pool, Flags: vs.Flags}
	f.Exec(t, `UPDATE work_outcome SET settle_at = now() - interval '1 hour' WHERE issue_id = $1`, issue)
	if _, err := outcomes.Settle(ctx, time.Now()); err != nil {
		t.Fatalf("settle: %v", err)
	}
	got := outcomesOf(t, f, issue)
	if len(got) != 1 || !got[0].Settled {
		t.Fatalf("outcome = %+v, want one settled outcome", got)
	}
	return got[0].Verdict, got[0].FailCause
}

// TestSettleWithoutVerifierUsesStepVerdict: with batch checks on and no check rows, a passed
// step makes the outcome pass.
func TestSettleWithoutVerifierUsesStepVerdict(t *testing.T) {
	verdict, _ := settleStepFixture(t, true, "pass")
	if verdict != "pass" {
		t.Fatalf("verdict = %q, want pass from the step verdict", verdict)
	}
}

// TestSettleFailedStepFailsOutcome: a failed step with a passed step still fails the outcome.
func TestSettleFailedStepFailsOutcome(t *testing.T) {
	verdict, cause := settleStepFixture(t, true, "pass", "fail")
	if verdict != "fail" || cause != "criteria" {
		t.Fatalf("verdict %q cause %q, want fail/criteria", verdict, cause)
	}
}

// TestSettleWithoutVerifierStaysUnverifiedWithoutSteps: no step verdict means unverified, as
// before.
func TestSettleWithoutVerifierStaysUnverifiedWithoutSteps(t *testing.T) {
	verdict, _ := settleStepFixture(t, true)
	if verdict != "unverified" {
		t.Fatalf("verdict = %q, want unverified", verdict)
	}
}

// TestSettleIgnoresStepVerdictsWhenFlagOff: with batch checks off, step verdicts do not
// decide the outcome.
func TestSettleIgnoresStepVerdictsWhenFlagOff(t *testing.T) {
	verdict, _ := settleStepFixture(t, false, "pass")
	if verdict != "unverified" {
		t.Fatalf("verdict = %q, want unverified with the flag off", verdict)
	}
}
