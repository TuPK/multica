package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/TuPK/multica/server/internal/testutil"
)

type watchFixture struct {
	principalFixture
	runtime, agent, project string
}

func newWatchFixture(t *testing.T) watchFixture {
	t.Helper()
	f, _ := newPrincipalFixture(t)
	runtime := f.Runtime(t, "watch runtime")
	return watchFixture{principalFixture: f, runtime: runtime, agent: f.Agent(t, "worker", runtime), project: f.Project(t, "watched")}
}

// issue adds an in-progress issue of the fixture's agent.
func (f watchFixture) issue(t *testing.T, title string, over ...testutil.Cols) string {
	t.Helper()
	cols := testutil.Cols{"project_id": f.project, "status": "in_progress", "assignee_type": "agent", "assignee_id": f.agent}
	for _, o := range over {
		for k, v := range o {
			cols[k] = v
		}
	}
	id := f.Issue(t, title, cols)
	f.Cleanup(t, "DELETE FROM issue_status_transition WHERE issue_id=$1", id)
	f.Cleanup(t, "DELETE FROM issue_wakeup WHERE issue_id=$1", id)
	return id
}

func (f watchFixture) run(t *testing.T, issue, status string, over ...testutil.Cols) string {
	t.Helper()
	cols := testutil.Cols{"issue_id": issue, "runtime_id": f.runtime, "status": status}
	if status == "completed" || status == "failed" || status == "cancelled" {
		cols["created_at"], cols["completed_at"] = testutil.Raw("now()-interval '2 hours'"), testutil.Raw("now()-interval '1 hour'")
	}
	for _, o := range over {
		for k, v := range o {
			cols[k] = v
		}
	}
	return f.Task(t, f.agent, cols)
}

func (f watchFixture) block(t *testing.T, issue, blocker string) {
	t.Helper()
	f.InsertNoID(t, "issue_blocker", testutil.Cols{"workspace_id": f.WorkspaceID, "issue_id": issue, "blocker_issue_id": blocker,
		"created_by_type": "member", "created_by_id": f.UserID}, "issue_id=$1 AND blocker_issue_id=$2", issue, blocker)
}

func (f watchFixture) snapshot(t *testing.T, project string) watchSnapshot {
	t.Helper()
	ctx := context.Background()
	tx, err := f.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	snap, err := loadWatchSnapshot(ctx, tx, parseTestUUID(t, f.WorkspaceID), parseTestUUID(t, project), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func (f watchFixture) want(t *testing.T, issue string, state watchState, kind watchKind) watchResult {
	t.Helper()
	got := classifyProject(f.snapshot(t, f.project), time.Now())[parseTestUUID(t, issue)]
	if got.State != state || got.Kind != kind {
		t.Errorf("got %q/%q, want %q/%q", got.State, got.Kind, state, kind)
	}
	return got
}

func TestWatchFindsIssueWithSpentBlockerRule(t *testing.T) {
	f := newWatchFixture(t)
	issue := f.issue(t, "released long ago")
	f.InsertNoID(t, "issue_wakeup", testutil.Cols{"id": testutil.Raw("gen_random_uuid()"), "workspace_id": f.WorkspaceID, "issue_id": issue,
		"instruction": "", "kind": "event", "mode": "continuous", "event_types": testutil.Raw("ARRAY['issue.status_changed']"), "timezone": "UTC",
		"condition": testutil.Raw(`'{"type":"blockers_done"}'::jsonb`), "condition_state": "ready", "enabled": true, "system_rule": "blockers_done"}, "issue_id=$1", issue)
	f.run(t, issue, "completed")
	f.want(t, issue, watchStalled, watchRunEndedOpen)
}

func TestWatchReportsLongDeferral(t *testing.T) {
	f := newWatchFixture(t)
	issue := f.issue(t, "deferred for days")
	f.run(t, issue, "deferred", testutil.Cols{"fire_at": testutil.Raw("now()+interval '135 hours'")})
	f.want(t, issue, watchLive, watchLongDeferral)
}

func TestWatchFindsChainBehindNeverStartedHead(t *testing.T) {
	f := newWatchFixture(t)
	head := f.issue(t, "head", testutil.Cols{"status": "todo"})
	next := f.issue(t, "next", testutil.Cols{"status": "backlog", "run_queued": true, "run_after_issue_ids": testutil.Raw("ARRAY['" + head + "']::uuid[]")})
	if got := f.want(t, head, watchStalled, watchHeadNotStarted); got.Behind != 1 {
		t.Errorf("behind = %d, want 1", got.Behind)
	}
	f.want(t, next, watchBehind, "")
}

func TestWatchIncludesTheRequest(t *testing.T) {
	f := newWatchFixture(t)
	request := f.issue(t, "request")
	f.run(t, request, "completed", testutil.Cols{"is_leader_task": true})
	f.want(t, request, watchStalled, watchRequestOpen)

	other := f.issue(t, "work")
	f.run(t, other, "running")
	f.want(t, request, watchLive, "")
}

func TestWatchTreatsMemberWorkAsPersonWait(t *testing.T) {
	f := newWatchFixture(t)
	issue := f.issue(t, "a person's", testutil.Cols{"assignee_type": "member", "assignee_id": f.UserID})
	f.want(t, issue, watchPerson, watchPersonAssigned)
}

func TestWatchFindsWakeupRunQueuedOnDeadRuntime(t *testing.T) {
	f := newWatchFixture(t)
	issue := f.issue(t, "waits for a dead machine")
	f.run(t, issue, "queued", testutil.Cols{"created_at": testutil.Raw("now()-interval '3 hours'"),
		"context": testutil.Raw(`'{"wakeup_id":"00000000-0000-0000-0000-000000000001"}'::jsonb`)})
	f.want(t, issue, watchPerson, watchQueueNotClaimed)
	f.Exec(t, "UPDATE agent_runtime SET last_seen_at=now()-interval '3 hours', status='offline' WHERE id=$1", f.runtime)
	f.want(t, issue, watchPerson, watchRuntimeOffline)
}

func TestWatchIgnoresShadowRuns(t *testing.T) {
	f := newWatchFixture(t)
	issue := f.issue(t, "only a shadow is queued")
	f.run(t, issue, "completed")
	f.run(t, issue, "queued", testutil.Cols{"context": testutil.Raw(`'{"durable_kind":"shadow"}'::jsonb`)})
	f.want(t, issue, watchStalled, watchRunEndedOpen)
}

func TestWatchSnapshotFollowsExternalBlocker(t *testing.T) {
	f := newWatchFixture(t)
	paused := f.Project(t, "paused", testutil.Cols{"status": "paused"})
	far := f.issue(t, "far", testutil.Cols{"project_id": paused})
	blocker := f.issue(t, "blocker", testutil.Cols{"project_id": paused})
	issue := f.issue(t, "blocked", testutil.Cols{"status": "blocked"})
	f.block(t, blocker, far)
	f.block(t, issue, blocker)

	snap := f.snapshot(t, f.project)
	if len(snap.Issues) != 3 || len(snap.InProject) != 1 {
		t.Fatalf("%d issues, %d in the project; want 3 and 1", len(snap.Issues), len(snap.InProject))
	}
	f.want(t, issue, watchPerson, watchWaitsOnHeldProject)

	f.run(t, far, "running")
	f.want(t, issue, watchLive, "")
}

func TestWatchSnapshotReadsReleaseAndProposal(t *testing.T) {
	f := newWatchFixture(t)
	issue, blocker := f.issue(t, "released"), f.issue(t, "blocker")
	f.block(t, issue, blocker)
	f.run(t, issue, "completed")
	f.Exec(t, "UPDATE issue SET status='done' WHERE id=$1", blocker)
	f.want(t, issue, watchStalled, watchReleaseMissed)

	proposal := f.issue(t, "decide", testutil.Cols{"status": "in_review", "description": "Needed by [it](mention://issue/" + issue + ")"})
	squad := f.Squad(t, "squad", f.agent)
	f.InsertNoID(t, "proposal", testutil.Cols{"id": testutil.Raw("gen_random_uuid()"), "workspace_id": f.WorkspaceID, "squad_id": squad, "issue_id": proposal,
		"created_by_type": "agent", "created_by_id": f.agent}, "issue_id=$1", proposal)
	f.want(t, issue, watchStalled, watchReleaseMissed) // a mention alone is not a wait
	f.Exec(t, "UPDATE issue SET status='blocked' WHERE id=$1", issue)
	f.want(t, issue, watchPerson, watchProposalPending)
	f.want(t, proposal, watchPerson, watchProposalPending)
}

func TestWatchSnapshotReadsWakeups(t *testing.T) {
	f := newWatchFixture(t)
	issue := f.issue(t, "sleeps")
	f.run(t, issue, "completed")
	wake := f.Insert(t, "issue_wakeup", testutil.Cols{"id": testutil.Raw("gen_random_uuid()"), "workspace_id": f.WorkspaceID, "issue_id": issue, "agent_id": f.agent,
		"instruction": "look again", "kind": "at", "mode": "once", "event_types": testutil.Raw("'{}'::text[]"), "timezone": "UTC", "enabled": true,
		"next_fire_at": testutil.Raw("now()+interval '1 hour'")})
	f.want(t, issue, watchLive, "")
	f.Exec(t, "UPDATE issue_wakeup SET enabled=false, disabled_at=now(), updated_at=now() WHERE id=$1", wake)
	f.want(t, issue, watchStalled, watchWakeDead)
	other := f.issue(t, "other")
	f.run(t, other, "running")
	f.Exec(t, `UPDATE issue_wakeup SET enabled=true, disabled_at=NULL, kind='event', next_fire_at=now(), condition=$2::jsonb WHERE id=$1`, wake,
		`{"type":"other_issue","state":"done","issue_id":"`+other+`"}`)
	f.want(t, issue, watchLive, "")
	f.Exec(t, `UPDATE issue_wakeup SET condition='{"type":"stalled"}'::jsonb WHERE id=$1`, wake)
	f.want(t, issue, watchStalled, watchRunEndedOpen)
}

type countingTx struct {
	pgx.Tx
	n int
}

func (c *countingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n++
	return c.Tx.Query(ctx, sql, args...)
}

func (c *countingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n++
	return c.Tx.QueryRow(ctx, sql, args...)
}

func (c *countingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.n++
	return c.Tx.Exec(ctx, sql, args...)
}

func TestWatchSnapshotQueryCount(t *testing.T) {
	f := newWatchFixture(t)
	ctx := context.Background()
	count := func(issues int) int {
		project := f.Project(t, fmt.Sprintf("size %d", issues))
		values := make([]string, issues)
		for i := range values {
			values[i] = fmt.Sprintf("(gen_random_uuid(),$1,$2,'n%d','in_progress','none','member',$3,0,(SELECT COALESCE(max(number),0) FROM issue WHERE workspace_id=$1)+%d)", i, i+1)
		}
		f.Exec(t, "INSERT INTO issue (id,workspace_id,project_id,title,status,priority,creator_type,creator_id,position,number) VALUES "+strings.Join(values, ","),
			f.WorkspaceID, project, f.UserID)
		f.Cleanup(t, "DELETE FROM issue WHERE project_id=$1", project)
		tx, err := f.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		counting := &countingTx{Tx: tx}
		snap, err := loadWatchSnapshot(ctx, counting, parseTestUUID(t, f.WorkspaceID), parseTestUUID(t, project), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Issues) != issues {
			t.Fatalf("%d issues, want %d", len(snap.Issues), issues)
		}
		return counting.n
	}
	if small, large := count(10), count(200); small != large {
		t.Errorf("%d queries for 10 issues, %d for 200", small, large)
	}
}
