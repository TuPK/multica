package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// watchClock runs the watch on a clock the test moves.
type watchClock struct {
	watchFixture
	s   *ProjectWatchService
	now time.Time
}

func newWatchClock(t *testing.T) *watchClock {
	t.Helper()
	flags := featureflag.NewStaticProvider()
	flags.Set(featureflags.ProjectWatch, featureflag.Rule{Default: true})
	c := &watchClock{watchFixture: newWatchFixture(t), now: time.Now()}
	c.svc.TaskSvc.FeatureFlags = featureflag.NewService(flags)
	c.s = &ProjectWatchService{Tasks: c.svc.TaskSvc, Now: func() time.Time { return c.now }}
	c.Cleanup(t, "DELETE FROM project_watch WHERE workspace_id=$1", c.WorkspaceID)
	c.Cleanup(t, "DELETE FROM project_watch_finding WHERE workspace_id=$1", c.WorkspaceID)
	return c
}

// pass moves the clock in one-minute ticks, as the job does.
func (c *watchClock) pass(t *testing.T, d time.Duration) {
	t.Helper()
	for end := c.now.Add(d); c.now.Before(end); {
		c.now = c.now.Add(time.Minute)
		c.look(t)
	}
}

func (c *watchClock) look(t *testing.T) {
	t.Helper()
	if err := c.s.EvaluateProject(context.Background(), parseTestUUID(t, c.project)); err != nil {
		t.Fatal(err)
	}
}

func (c *watchClock) findings(t *testing.T) []db.ProjectWatchFinding {
	t.Helper()
	rows, err := c.q.ListOpenWatchFindings(context.Background(), db.ListOpenWatchFindingsParams{ProjectID: parseTestUUID(t, c.project), WorkspaceID: parseTestUUID(t, c.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (c *watchClock) one(t *testing.T, kind watchKind, confirmed bool) db.ProjectWatchFinding {
	t.Helper()
	rows := c.findings(t)
	if len(rows) != 1 {
		t.Fatalf("%d open findings, want 1", len(rows))
	}
	if rows[0].Kind != string(kind) || rows[0].ConfirmedAt.Valid != confirmed {
		t.Fatalf("finding %s confirmed %v, want %s %v", rows[0].Kind, rows[0].ConfirmedAt.Valid, kind, confirmed)
	}
	return rows[0]
}

func (c *watchClock) state(t *testing.T) db.ProjectWatch {
	t.Helper()
	w, err := c.q.GetProjectWatch(context.Background(), db.GetProjectWatchParams{ProjectID: parseTestUUID(t, c.project), WorkspaceID: parseTestUUID(t, c.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// stall adds an issue whose only run ended.
func (c *watchClock) stall(t *testing.T) string {
	t.Helper()
	issue := c.issue(t, "stalled")
	c.watchFixture.run(t, issue, "completed")
	return issue
}

func TestWatchConfirmsAfterGrace(t *testing.T) {
	c := newWatchClock(t)
	c.stall(t)
	c.look(t)
	c.pass(t, 19*time.Minute)
	c.one(t, watchRunEndedOpen, false)
	if s := c.state(t); s.State != "healthy" {
		t.Errorf("state = %s before the finding is confirmed", s.State)
	}
	c.pass(t, time.Minute)
	c.one(t, watchRunEndedOpen, true)
	if s := c.state(t); s.State != "stalled" || !s.NoLiveSince.Valid {
		t.Errorf("state = %s, no_live_since set %v; want stalled and set", s.State, s.NoLiveSince.Valid)
	}
}

func TestWatchKeepsCountersWhenKindChanges(t *testing.T) {
	c := newWatchClock(t)
	issue := c.stall(t)
	c.look(t)
	c.pass(t, 20*time.Minute)
	before := c.one(t, watchRunEndedOpen, true)
	c.Exec(t, "UPDATE project_watch_finding SET lead_wakes=2 WHERE id=$1", before.ID)
	c.watchFixture.run(t, issue, "failed", testutil.Cols{"failure_reason": "agent_error", "completed_at": testutil.Raw("now()")})
	c.pass(t, time.Minute)
	if after := c.one(t, watchRunFailed, true); after.ID != before.ID || after.LeadWakes != 2 {
		t.Errorf("finding changed or lost its counters: %d wakes", after.LeadWakes)
	}
}

// A warning on running work says nothing about the time after it ends.
func TestWatchRestartsGraceWhenWorkStops(t *testing.T) {
	c := newWatchClock(t)
	issue := c.issue(t, "long run")
	run := c.watchFixture.run(t, issue, "running", testutil.Cols{"started_at": testutil.Raw("now()-interval '13 hours'"), "created_at": testutil.Raw("now()-interval '13 hours'")})
	c.look(t)
	c.pass(t, 21*time.Minute)
	c.one(t, watchRunTooLong, true)
	if s := c.state(t); s.State != "healthy" {
		t.Errorf("state = %s while the work runs", s.State)
	}
	c.Exec(t, "UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE id=$1", run)
	c.pass(t, time.Minute)
	c.one(t, watchRunEndedOpen, false)
}

func TestWatchReopensWithinADay(t *testing.T) {
	c := newWatchClock(t)
	issue := c.stall(t)
	c.look(t)
	first := c.one(t, watchRunEndedOpen, false)
	c.Exec(t, "UPDATE project_watch_finding SET lead_wakes=3 WHERE id=$1", first.ID)
	free := func(d time.Duration) {
		run := c.watchFixture.run(t, issue, "running", testutil.Cols{"started_at": testutil.Raw("now()+interval '1 year'")})
		c.look(t)
		if n := len(c.findings(t)); n != 0 {
			t.Fatalf("%d findings while the issue runs", n)
		}
		c.now = c.now.Add(d)
		c.Exec(t, "DELETE FROM agent_task_queue WHERE id=$1", run)
		c.look(t)
	}
	free(23 * time.Hour)
	if got := c.one(t, watchRunEndedOpen, false); got.ID != first.ID || got.LeadWakes != 3 || !got.FirstSeenAt.Time.After(first.FirstSeenAt.Time) {
		t.Errorf("a stall after 23h did not reopen the finding with its counters")
	}
	free(25 * time.Hour)
	if got := c.one(t, watchRunEndedOpen, false); got.ID == first.ID || got.LeadWakes != 0 {
		t.Errorf("a stall after 25h reopened the old finding")
	}
}

func TestWatchClearsFindingsWhenProjectPauses(t *testing.T) {
	c := newWatchClock(t)
	c.stall(t)
	c.look(t)
	c.pass(t, 20*time.Minute)
	c.Exec(t, "UPDATE project SET status='paused' WHERE id=$1", c.project)
	c.pass(t, time.Minute)
	if n := len(c.findings(t)); n != 0 {
		t.Errorf("%d findings of a paused project", n)
	}
	if s := c.state(t); s.State != "held" || s.NoLiveSince.Valid {
		t.Errorf("state = %s, want held", s.State)
	}
	c.Exec(t, "UPDATE project SET status='in_progress' WHERE id=$1", c.project)
	c.pass(t, time.Minute)
	c.one(t, watchRunEndedOpen, false)
}

func TestWatchFinishesWithTheLastIssue(t *testing.T) {
	c := newWatchClock(t)
	issue := c.stall(t)
	c.look(t)
	c.Exec(t, "UPDATE issue SET status='done' WHERE id=$1", issue)
	c.pass(t, time.Minute)
	if s := c.state(t); s.State != "finished" || len(c.findings(t)) != 0 {
		t.Errorf("state = %s with %d findings, want finished with none", s.State, len(c.findings(t)))
	}
}

func TestWatchRestartsGraceAfterDowntime(t *testing.T) {
	c := newWatchClock(t)
	c.stall(t)
	waiting := c.issue(t, "queued")
	c.watchFixture.run(t, waiting, "queued")
	c.look(t)
	c.now = c.now.Add(3 * time.Hour)
	for range 2 {
		c.look(t)
		for _, f := range c.findings(t) {
			if f.ConfirmedAt.Valid {
				t.Errorf("%s is confirmed right after the server came back", f.Kind)
			}
		}
		c.now = c.now.Add(time.Minute)
	}
	if n := len(c.findings(t)); n != 2 {
		t.Errorf("%d findings, want 2", n)
	}
}

func TestWatchResolvesWhenIssueLeavesProject(t *testing.T) {
	c := newWatchClock(t)
	issue := c.stall(t)
	c.stall(t)
	c.look(t)
	other := c.Project(t, "other")
	c.Exec(t, "UPDATE issue SET project_id=$2 WHERE id=$1", issue, other)
	c.pass(t, time.Minute)
	c.one(t, watchRunEndedOpen, false)
	if err := c.s.EvaluateProject(context.Background(), parseTestUUID(t, other)); err != nil {
		t.Fatal(err)
	}
	if n := c.Count(t, "SELECT count(*) FROM project_watch_finding WHERE issue_id=$1 AND project_id=$2 AND resolved_at IS NULL", issue, other); n != 1 {
		t.Errorf("the new project has %d findings of the issue, want 1", n)
	}
}

func TestWatchDoesNotCountItsOwnRunsAsProgress(t *testing.T) {
	c := newWatchClock(t)
	issue := c.stall(t)
	c.look(t)
	since := c.state(t).NoLiveSince
	c.watchFixture.run(t, issue, "running", testutil.Cols{"started_at": testutil.Raw("now()"), "context": testutil.Raw(`'{"wakeup_system":"project_watch"}'::jsonb`)})
	c.pass(t, time.Minute)
	if s := c.state(t); s.State != "healthy" || s.NoLiveSince != since {
		t.Errorf("state = %s, no_live_since moved %v", s.State, s.NoLiveSince != since)
	}
	c.watchFixture.run(t, c.issue(t, "real work"), "running", testutil.Cols{"started_at": testutil.Raw("now()")})
	c.pass(t, time.Minute)
	if c.state(t).NoLiveSince.Valid {
		t.Error("no_live_since is set while real work runs")
	}
}

func TestWatchVisitsEveryProjectAcrossTicks(t *testing.T) {
	c := newWatchClock(t)
	projects := []string{c.project, c.Project(t, "second"), c.Project(t, "third")}
	for i, p := range projects {
		c.watchFixture.run(t, c.issue(t, "work", testutil.Cols{"project_id": p}), "completed")
		// Older than any row another test left behind, so these come first.
		c.Exec(t, "INSERT INTO project_watch (project_id, workspace_id, evaluated_at) VALUES ($1,$2,'1900-01-01'::timestamptz + make_interval(days=>$3))", p, c.WorkspaceID, i)
	}
	c.s.Limit = 1
	for range projects {
		if n, err := c.s.Tick(context.Background()); err != nil || n != 1 {
			t.Fatalf("tick read %d projects: %v", n, err)
		}
	}
	if n := c.Count(t, "SELECT count(*) FROM project_watch WHERE workspace_id=$1 AND evaluated_at > '2000-01-01'", c.WorkspaceID); n != 3 {
		t.Errorf("%d of 3 projects were read", n)
	}
}

func TestWatchContinuesPastAFailingProject(t *testing.T) {
	c := newWatchClock(t)
	second := c.Project(t, "second")
	for i, p := range []string{c.project, second} {
		c.watchFixture.run(t, c.issue(t, "work", testutil.Cols{"project_id": p}), "completed")
		c.Exec(t, "INSERT INTO project_watch (project_id, workspace_id, evaluated_at) VALUES ($1,$2,'1900-01-01'::timestamptz + make_interval(days=>$3))", p, c.WorkspaceID, i)
	}
	c.s.Limit = 2
	// More sub-issues in other projects than a snapshot follows.
	parent := c.issue(t, "too many waits")
	c.Exec(t, `INSERT INTO issue (id,workspace_id,project_id,parent_issue_id,title,status,priority,creator_type,creator_id,position,number)
		SELECT gen_random_uuid(),$1,$2,$3,'far','todo','none','member',$4,0,100000+n FROM generate_series(1,501) n`, c.WorkspaceID, c.Project(t, "far"), parent, c.UserID)
	c.Cleanup(t, "DELETE FROM issue WHERE parent_issue_id=$1", parent)
	if _, err := c.s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := c.state(t); !s.LastError.Valid || !s.ErrorSince.Valid {
		t.Error("the failure is not recorded")
	}
	if n := c.Count(t, "SELECT count(*) FROM project_watch_finding WHERE project_id=$1", second); n != 1 {
		t.Errorf("the next project has %d findings, want 1", n)
	}
	c.Exec(t, "UPDATE issue SET parent_issue_id=NULL, title='freed' WHERE parent_issue_id=$1", parent)
	c.Cleanup(t, "DELETE FROM issue WHERE workspace_id=$1 AND title='freed'", c.WorkspaceID)
	c.look(t)
	if s := c.state(t); s.LastError.Valid || s.ErrorSince.Valid {
		t.Error("a later success did not clear the error")
	}
}

func TestWatchDoesNothingWhenFlagOff(t *testing.T) {
	c := newWatchClock(t)
	c.stall(t)
	c.svc.TaskSvc.FeatureFlags = featureflag.NewService(featureflag.NewStaticProvider())
	if n, err := c.s.Tick(context.Background()); err != nil || n != 0 {
		t.Fatalf("tick read %d projects: %v", n, err)
	}
	if n := len(c.findings(t)); n != 0 {
		t.Errorf("%d findings with the flag off", n)
	}
}

func TestWatchPurgesOldFindings(t *testing.T) {
	c := newWatchClock(t)
	issue := c.stall(t)
	c.look(t)
	id := c.one(t, watchRunEndedOpen, false).ID
	for _, tc := range []struct{ days, want int }{{89, 1}, {91, 0}} {
		c.Exec(t, "UPDATE project_watch_finding SET resolved_at=$2::timestamptz-make_interval(days=>$3) WHERE id=$1", id, c.now, tc.days)
		if err := c.s.purge(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := c.Count(t, "SELECT count(*) FROM project_watch_finding WHERE id=$1 AND issue_id=$2", id, issue); n != tc.want {
			t.Errorf("%d rows after %d days, want %d", n, tc.days, tc.want)
		}
	}
}

// With many projects each one waits long for its turn. That is not downtime.
func TestWatchConfirmsWhenEachTurnComesLate(t *testing.T) {
	c := newWatchClock(t)
	c.stall(t)
	other := c.Project(t, "other")
	c.watchFixture.run(t, c.issue(t, "work", testutil.Cols{"project_id": other}), "completed")
	c.look(t)
	for range 2 {
		for range 12 {
			c.now = c.now.Add(time.Minute)
			if err := c.s.EvaluateProject(context.Background(), parseTestUUID(t, other)); err != nil {
				t.Fatal(err)
			}
		}
		c.look(t)
	}
	c.one(t, watchRunEndedOpen, true)
}
