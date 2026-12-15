package service

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// batchRunFixture is a done issue with one open agent-judgment criterion, a sampled outcome, a
// verifier other than the doer, and the batch flag on. cap is the workspace's daily token cap.
func batchRunFixture(t *testing.T, cap int64) (verificationFixture, string) {
	t.Helper()
	vf := newVerificationFixture(t)
	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.DurableOutcomes, featureflag.Rule{Default: true})
	provider.Set(featureflags.DurableBatchChecks, featureflag.Rule{Default: true})
	vf.checks.Flags = featureflag.NewService(provider)

	issue := vf.doneIssue(t, vf.doer)
	vf.addCriterion(t, issue, "The page loads quickly", "agent_judgment", map[string]any{"rubric": "Judge the page load"})
	vf.Exec(t, `UPDATE work_outcome SET sampled = true WHERE issue_id = $1`, issue)
	vf.setVerifierSettings(t, map[string]any{
		"outcome_verifier_agent_id":     vf.verifier,
		"durable_check_daily_token_cap": cap,
	})
	return vf, issue
}

func verificationTasksOn(t *testing.T, vf verificationFixture, issue string) int {
	t.Helper()
	return vf.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND context->>'durable_kind' = 'verification'`, issue)
}

// TestBatchChecksStartsAVerifierWithinBudget: with a budget and a verifier, the batch run starts
// the agent check as one verification task, and a second run starts nothing more.
func TestBatchChecksStartsAVerifierWithinBudget(t *testing.T) {
	vf, issue := batchRunFixture(t, 1_000_000)
	ctx := context.Background()

	n, err := vf.checks.BatchChecks(ctx, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("first run = %d, %v; want one task", n, err)
	}
	if got := verificationTasksOn(t, vf, issue); got != 1 {
		t.Fatalf("verification tasks = %d, want 1", got)
	}
	if n, err := vf.checks.BatchChecks(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("second run = %d, %v; want nothing new while the check is pending", n, err)
	}
}

// TestBatchChecksWaitsWithoutBudget: the default cap of zero starts no checks at all.
func TestBatchChecksWaitsWithoutBudget(t *testing.T) {
	vf, issue := batchRunFixture(t, 0)

	if n, err := vf.checks.BatchChecks(context.Background(), time.Now()); err != nil || n != 0 {
		t.Fatalf("run = %d, %v; want nothing with a zero cap", n, err)
	}
	if got := verificationTasksOn(t, vf, issue); got != 0 {
		t.Fatalf("verification tasks = %d, want 0", got)
	}
}

// TestBatchChecksStopsWhenTheBudgetIsSpent: verification tokens used in the last 24 hours count
// against the cap; once they reach it, nothing starts.
func TestBatchChecksStopsWhenTheBudgetIsSpent(t *testing.T) {
	vf, issue := batchRunFixture(t, 100)
	ctx := context.Background()
	task := vf.Task(t, vf.verifier, testutil.Cols{
		"issue_id": issue, "status": "completed", "completed_at": testutil.Raw("now()"),
		"context": testutil.Raw(`'{"durable_kind":"verification"}'::jsonb`),
	})
	vf.Insert(t, "task_usage", testutil.Cols{
		"task_id": task, "provider": "test", "model": "test", "input_tokens": 100, "output_tokens": 0,
	})

	spent, err := vf.checks.Queries.SumVerificationTokensSince(ctx, db.SumVerificationTokensSinceParams{
		WorkspaceID: util.MustParseUUID(vf.WorkspaceID), Since: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true},
	})
	if err != nil || spent != 100 {
		t.Fatalf("spent = %d, %v; want the 100 tokens of the verification task counted", spent, err)
	}
	if n, err := vf.checks.BatchChecks(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("run = %d, %v; want nothing once 100 tokens are spent against a cap of 100", n, err)
	}
}

// TestBatchChecksNeverStartsInAnInPlaceProject: a project whose local directory is in_place, or has
// no mode (which the daemon reads as in_place), gets no verification task. A worktree project does.
func TestBatchChecksNeverStartsInAnInPlaceProject(t *testing.T) {
	cases := []struct {
		name string
		ref  string
		want int
	}{
		{"in place", `'{"local_path":"/tmp/a","daemon_id":"d","execution_mode":"in_place"}'::jsonb`, 0},
		{"no mode", `'{"local_path":"/tmp/a","daemon_id":"d"}'::jsonb`, 0},
		{"worktree", `'{"local_path":"/tmp/a","daemon_id":"d","execution_mode":"worktree"}'::jsonb`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf, issue := batchRunFixture(t, 1_000_000)
			project := vf.Project(t, "batch project")
			vf.Exec(t, `UPDATE issue SET project_id = $2 WHERE id = $1`, issue, project)
			vf.Insert(t, "project_resource", testutil.Cols{
				"project_id": project, "workspace_id": vf.WorkspaceID, "resource_type": "local_directory",
				"resource_ref": testutil.Raw(tc.ref),
			})

			n, err := vf.checks.BatchChecks(context.Background(), time.Now())
			if err != nil || n != tc.want {
				t.Fatalf("run = %d, %v; want %d", n, err, tc.want)
			}
			if got := verificationTasksOn(t, vf, issue); got != tc.want {
				t.Fatalf("verification tasks = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestBatchChecksDoesNothingWithTheFlagOff: with durable_batch_checks off, the batch run is a no-op
// even when a budget and a verifier are set.
func TestBatchChecksDoesNothingWithTheFlagOff(t *testing.T) {
	vf, issue := batchRunFixture(t, 1_000_000)
	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.DurableOutcomes, featureflag.Rule{Default: true})
	provider.Set(featureflags.DurableBatchChecks, featureflag.Rule{Default: false})
	vf.checks.Flags = featureflag.NewService(provider)

	if n, err := vf.checks.BatchChecks(context.Background(), time.Now()); err != nil || n != 0 {
		t.Fatalf("run = %d, %v; want nothing with the flag off", n, err)
	}
	if got := verificationTasksOn(t, vf, issue); got != 0 {
		t.Fatalf("verification tasks = %d, want 0", got)
	}
}
