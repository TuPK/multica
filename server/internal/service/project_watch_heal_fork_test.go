package service

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// actClock is a watched project whose findings are ready to act on.
type actClock struct{ *watchClock }

func newActClock(t *testing.T) actClock {
	t.Helper()
	c := actClock{newWatchClock(t)}
	c.Exec(t, "UPDATE agent_runtime SET status='online', last_seen_at=now()+interval '1 year' WHERE id=$1", c.runtime)
	return c
}

// confirmed reads the project until its one finding is confirmed.
func (c actClock) confirmed(t *testing.T, kind watchKind) db.ProjectWatchFinding {
	t.Helper()
	c.look(t)
	c.pass(t, 20*time.Minute)
	return c.one(t, kind, true)
}

// failed adds an issue whose only run failed for a reason of the platform.
func (c actClock) failed(t *testing.T, over ...testutil.Cols) (issue, run string) {
	t.Helper()
	issue = c.issue(t, "failed", over...)
	run = c.watchFixture.run(t, issue, "failed", testutil.Cols{"failure_reason": "timeout", "attempt": 2, "max_attempts": 2})
	return issue, run
}

func (c actClock) runs(t *testing.T, issue string) []db.AgentTaskQueue {
	t.Helper()
	rows, err := c.q.ListTasksByIssue(context.Background(), parseTestUUID(t, issue))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func must(t *testing.T, want bool) func(bool, error) {
	t.Helper()
	return func(did bool, err error) {
		t.Helper()
		if err != nil || did != want {
			t.Fatalf("acted = %v (%v), want %v", did, err, want)
		}
	}
}

func TestRetryKeepsTheOriginalAttribution(t *testing.T) {
	c := newActClock(t)
	issue, run := c.failed(t)
	c.Exec(t, "UPDATE agent_task_queue SET originator_user_id=$2, accountable_user_id=$2, originator_source='delegation', is_leader_task=true WHERE id=$1", run, c.UserID)
	f := c.confirmed(t, watchRunFailedInfra)
	must(t, true)(c.s.retryRun(context.Background(), f))

	rows := c.runs(t, issue)
	if len(rows) != 2 {
		t.Fatalf("%d runs, want the failed one and its retry", len(rows))
	}
	parent, child := rows[0], rows[1]
	if util.UUIDToString(parent.ID) != run {
		parent, child = child, parent
	}
	if child.OriginatorUserID != parent.OriginatorUserID || child.AccountableUserID != parent.AccountableUserID || child.OriginatorSource != parent.OriginatorSource ||
		child.IsLeaderTask != parent.IsLeaderTask || child.RetryOfTaskID != parent.ID || child.Status != "queued" || child.Attempt != 3 || child.MaxAttempts != 3 {
		t.Errorf("the retry does not continue its parent: %+v", child)
	}
	for _, task := range rows {
		if class, err := RunClassOfTask(context.Background(), c.q, task); err != nil || class != RunClassDelegated {
			t.Errorf("run class = %s (%v), want delegated", class, err)
		}
	}
	if after := c.findings(t)[0]; after.HealCount != 1 || !after.LastHealAt.Time.Equal(watchTime(c.now).Time) {
		t.Errorf("heal_count = %d at %v", after.HealCount, after.LastHealAt.Time)
	}
	// The same finding, as a second server read it, does nothing more.
	must(t, false)(c.s.retryRun(context.Background(), f))
	if n := len(c.runs(t, issue)); n != 2 {
		t.Errorf("%d runs after a second try", n)
	}
}

func TestRetryIsHeldByBudgetLikeItsParent(t *testing.T) {
	c := newActClock(t)
	issue, run := c.failed(t)
	c.Exec(t, "UPDATE agent_task_queue SET originator_source='delegation' WHERE id=$1", run)
	f := c.confirmed(t, watchRunFailedInfra)
	must(t, true)(c.s.retryRun(context.Background(), f))
	c.Exec(t, "UPDATE workspace SET company_state='paused' WHERE id=$1", c.WorkspaceID)
	for _, task := range c.runs(t, issue) {
		if task.Status != "queued" {
			continue
		}
		refusal, err := c.svc.TaskSvc.claimRefusalFor(context.Background(), c.q, parseTestUUID(t, c.WorkspaceID), task)
		if err != nil || refusal == nil || refusal.Reason != VerdictReasonCompanyPaused {
			t.Errorf("claim refusal = %+v (%v), want company_paused", refusal, err)
		}
	}
}

func TestRetryRestoresOnlyThePlatformsBlockedStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		by   func(c actClock, run string) (task string, at string)
		want string
	}{
		{"the platform, for this run", func(_ actClock, run string) (string, string) { return run, "now()" }, "in_progress"},
		{"the agent, during the run", func(_ actClock, run string) (string, string) { return run, "now()-interval '90 minutes'" }, "blocked"},
		{"a person", func(actClock, string) (string, string) { return "", "now()" }, "blocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newActClock(t)
			issue, run := c.failed(t)
			c.Exec(t, "UPDATE issue SET status='blocked' WHERE id=$1", issue)
			task, at := tc.by(c, run)
			c.Exec(t, "UPDATE issue_status_transition SET task_id=NULLIF($2,'')::uuid, created_at="+at+" WHERE issue_id=$1", issue, task)
			must(t, true)(c.s.retryRun(context.Background(), c.confirmed(t, watchRunFailedInfra)))
			var status string
			if err := c.Pool.QueryRow(context.Background(), "SELECT status FROM issue WHERE id=$1", issue).Scan(&status); err != nil || status != tc.want {
				t.Errorf("status = %s (%v), want %s", status, err, tc.want)
			}
		})
	}
}

func TestRetrySkipsWhenTheProjectChanged(t *testing.T) {
	for name, change := range map[string]string{
		"a run started":      "INSERT INTO agent_task_queue(agent_id,runtime_id,issue_id,status) SELECT assignee_id,(SELECT runtime_id FROM agent WHERE id=assignee_id),id,'queued' FROM issue WHERE id=$1",
		"the project paused": "UPDATE project SET status='paused' WHERE id=(SELECT project_id FROM issue WHERE id=$1)",
		"the company paused": "UPDATE workspace SET company_state='paused' WHERE id=(SELECT workspace_id FROM issue WHERE id=$1)",
		"the issue closed":   "UPDATE issue SET status='done' WHERE id=$1",
	} {
		t.Run(name, func(t *testing.T) {
			c := newActClock(t)
			issue, _ := c.failed(t)
			f := c.confirmed(t, watchRunFailedInfra)
			c.Exec(t, change, issue)
			before := len(c.runs(t, issue))
			c.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", issue)
			must(t, false)(c.s.retryRun(context.Background(), f))
			if after := len(c.runs(t, issue)); after != before {
				t.Errorf("%d runs, want %d", after, before)
			}
		})
	}
}

// A run the platform must not repeat goes to the lead at once instead of waiting for ever.
func TestRetryHandsAutopilotRunsToTheLead(t *testing.T) {
	c := newActClock(t)
	issue, run := c.failed(t)
	autopilot, _ := c.autopilotWithTrigger(t, c.agent, c.UserID, c.UserID)
	c.Exec(t, "UPDATE agent_task_queue SET autopilot_run_id=$2 WHERE id=$1", run, c.Insert(t, "autopilot_run", testutil.Cols{"autopilot_id": autopilot, "source": "schedule", "status": "completed"}))
	must(t, false)(c.s.retryRun(context.Background(), c.confirmed(t, watchRunFailedInfra)))
	if n, heals := len(c.runs(t, issue)), c.findings(t)[0].HealCount; n != 1 || heals != watchMaxHeals {
		t.Errorf("%d runs, heal_count %d; want 1 run and no repair left", n, heals)
	}
}

func TestRearmReleasesAnUnblockedIssueOnce(t *testing.T) {
	c := newActClock(t)
	blocker := c.issue(t, "blocker")
	issue := c.issue(t, "released")
	c.block(t, issue, blocker)
	var rule string
	if err := c.Pool.QueryRow(context.Background(), "SELECT id FROM issue_wakeup WHERE issue_id=$1 AND system_rule='blockers_done'", issue).Scan(&rule); err != nil {
		t.Fatal(err)
	}
	c.Exec(t, "UPDATE issue SET status='done' WHERE id=$1", blocker)
	c.Exec(t, "UPDATE issue_wakeup SET condition_state='ready', next_fire_at=NULL WHERE id=$1", rule) // the signal was lost
	c.Exec(t, "DELETE FROM issue_wakeup_receipt WHERE wakeup_id=$1", rule)
	f := c.confirmed(t, watchReleaseMissed)
	must(t, true)(c.s.rearmRelease(context.Background(), f))
	must(t, false)(c.s.rearmRelease(context.Background(), f))
	wakeups := &IssueWakeupService{Tasks: c.svc.TaskSvc}
	for range 2 {
		w, err := c.q.LocklessWakeup(context.Background(), parseTestUUID(t, rule))
		if err != nil {
			t.Fatal(err)
		}
		if errs := wakeups.dispatchFromTick(context.Background(), w); len(errs) > 0 {
			t.Fatal(errs)
		}
	}
	c.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", issue)
	if n := len(c.runs(t, issue)); n != 1 {
		t.Errorf("%d runs after the signal was repeated, want 1", n)
	}
}

func TestPromoteNeedsSuccessOnSameRuntimeAndModel(t *testing.T) {
	c := newActClock(t)
	c.Exec(t, "UPDATE agent SET model='large' WHERE id=$1", c.agent)
	issue, parent := c.failed(t)
	c.Exec(t, "UPDATE agent_task_queue SET failure_reason='agent_error.provider_quota_limit' WHERE id=$1", parent)
	run := c.watchFixture.run(t, issue, "deferred", testutil.Cols{"fire_at": testutil.Raw("now()+interval '3 days'"), "created_at": testutil.Raw("now()-interval '1 hour'"), "retry_of_task_id": parent})
	f := c.confirmed(t, watchLongDeferral)
	reopened := func() bool {
		t.Helper()
		rows, err := c.q.ListWatchFacts(context.Background(), db.ListWatchFactsParams{WorkspaceID: parseTestUUID(t, c.WorkspaceID), Ids: []pgtype.UUID{parseTestUUID(t, issue)}})
		if err != nil || len(rows) != 1 {
			t.Fatalf("%d facts (%v)", len(rows), err)
		}
		return rows[0].ReopenedRunID.Valid
	}
	success := func(agent, runtime, started string) {
		t.Helper()
		c.Task(t, agent, testutil.Cols{"runtime_id": runtime, "status": "completed", "started_at": testutil.Raw(started), "completed_at": testutil.Raw("now()")})
	}
	other := c.Runtime(t, "another machine")
	small := c.Agent(t, "small", c.runtime, testutil.Cols{"model": "small"})
	success(c.agent, other, "now()-interval '5 minutes'")
	success(small, c.runtime, "now()-interval '5 minutes'")
	success(c.agent, c.runtime, "now()-interval '61 minutes'") // it began before the limit was hit
	if reopened() {
		t.Fatal("the limit reads as reopened without a later success on the same runtime and model")
	}
	must(t, false)(c.s.promoteDeferred(context.Background(), f))
	success(c.agent, c.runtime, "now()-interval '5 minutes'")
	if !reopened() {
		t.Fatal("a later success on the same runtime and model does not reopen the limit")
	}
	must(t, true)(c.s.promoteDeferred(context.Background(), f))
	task, err := c.q.GetAgentTask(context.Background(), parseTestUUID(t, run))
	if err != nil || task.FireAt.Time.After(time.Now()) {
		t.Errorf("the run still waits until %v (%v)", task.FireAt.Time, err)
	}
}
