package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// simulation is a project that the server may act on, with a clock of its own.
type simulation struct {
	actClock
	squad, lead string
	start       time.Time
	// ends says how a run that began ends, five minutes later. nil: it completes.
	ends func(run db.AgentTaskQueue) string
	log  []simEvent
	seen map[string]bool
}

type simEvent struct {
	at   time.Duration
	what string // lead, retry or notice, with its reason
}

func newSimulation(t *testing.T) *simulation {
	t.Helper()
	s := &simulation{actClock: newActClock(t), seen: map[string]bool{}}
	s.setAct(true)
	s.squad, s.lead, _ = s.newSquad(t, "squad")
	s.Cleanup(t, "DELETE FROM inbox_item WHERE workspace_id=$1", s.WorkspaceID)
	s.start = s.now
	return s
}

func (s *simulation) setAct(on bool) {
	flags := featureflag.NewStaticProvider()
	flags.Set(featureflags.ProjectWatch, featureflag.Rule{Default: true})
	flags.Set(featureflags.ProjectWatchAct, featureflag.Rule{Default: on})
	s.svc.TaskSvc.FeatureFlags = featureflag.NewService(flags)
}

// work is an issue of the squad whose last run ended with this status an hour ago.
func (s *simulation) work(t *testing.T, status string, over ...testutil.Cols) string {
	t.Helper()
	issue := s.issue(t, "squad work", testutil.Cols{"assignee_type": "squad", "assignee_id": s.squad})
	if status != "" {
		s.watchFixture.run(t, issue, status, append([]testutil.Cols{{"agent_id": s.lead}}, over...)...)
	}
	return issue
}

// play runs the clock. Every new run is written with the simulated time and ends five
// minutes later. Between the minutes where something is due, it reads every step minutes.
func (s *simulation) play(t *testing.T, d, step time.Duration) {
	t.Helper()
	ctx := context.Background()
	for end := s.now.Add(d); s.now.Before(end); {
		s.now = s.now.Add(step)
		if step > watchDowntime {
			s.s.markRead(s.now) // the job read every minute; the clock only skips over it
		}
		s.look(t)
		rows, err := s.Pool.Query(ctx, `SELECT t.id::text, t.status, COALESCE(t.context->>'wakeup_system',''), COALESCE(t.retry_of_task_id::text,'')
			FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id WHERE i.project_id=$1 AND t.status IN ('queued','running')`, s.project)
		if err != nil {
			t.Fatal(err)
		}
		type run struct{ id, status, system, retry string }
		var runs []run
		for rows.Next() {
			var r run
			if err := rows.Scan(&r.id, &r.status, &r.system, &r.retry); err != nil {
				t.Fatal(err)
			}
			runs = append(runs, r)
		}
		rows.Close()
		for _, r := range runs {
			if !s.seen[r.id] {
				s.seen[r.id] = true
				switch {
				case r.system == SystemRuleProjectWatch:
					s.note("lead")
				case r.retry != "":
					s.note("retry")
				}
				s.Exec(t, "UPDATE agent_task_queue SET status='running', created_at=$2, started_at=$2, dispatched_at=$2 WHERE id=$1", r.id, s.now)
				continue
			}
			task, err := s.q.GetAgentTask(ctx, parseTestUUID(t, r.id))
			if err != nil {
				t.Fatal(err)
			}
			if s.now.Sub(task.StartedAt.Time) < 5*time.Minute {
				continue
			}
			status := "completed"
			if s.ends != nil {
				status = s.ends(task)
			}
			switch status {
			case "":
			case "quota":
				s.Exec(t, "UPDATE agent_task_queue SET status='failed', failure_reason='agent_error.provider_quota_limit', completed_at=$2 WHERE id=$1", r.id, s.now)
			case "failed":
				s.Exec(t, "UPDATE agent_task_queue SET status='failed', failure_reason='agent_error', completed_at=$2 WHERE id=$1", r.id, s.now)
			default:
				s.Exec(t, "UPDATE agent_task_queue SET status=$3, completed_at=$2 WHERE id=$1", r.id, s.now, status)
			}
		}
		var fresh []string
		nrows, err := s.Pool.Query(ctx, "SELECT id::text, details->>'reason' FROM inbox_item WHERE workspace_id=$1 AND type='project_stalled'", s.WorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for nrows.Next() {
			var id, reason string
			if err := nrows.Scan(&id, &reason); err != nil {
				t.Fatal(err)
			}
			if !s.seen[id] {
				s.seen[id] = true
				fresh = append(fresh, reason)
			}
		}
		nrows.Close()
		for _, reason := range fresh {
			s.note("notice " + reason)
		}
	}
}

func (s *simulation) note(what string) { s.log = append(s.log, simEvent{s.now.Sub(s.start), what}) }

func (s *simulation) times(prefix string) []time.Duration {
	var out []time.Duration
	for _, e := range s.log {
		if len(e.what) >= len(prefix) && e.what[:len(prefix)] == prefix {
			out = append(out, e.at)
		}
	}
	return out
}

func near(got []time.Duration, want ...time.Duration) bool {
	return slices.EqualFunc(got, want, func(a, b time.Duration) bool { return a >= b-2*time.Minute && a <= b+2*time.Minute })
}

// G7: no rule, no wakeup, nobody asked for anything.
func TestProjectWithoutAnyRuleIsWatched(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed")
	var rules int
	if err := s.Pool.QueryRow(context.Background(), "SELECT count(*) FROM issue_wakeup WHERE workspace_id=$1", s.WorkspaceID).Scan(&rules); err != nil || rules != 0 {
		t.Fatalf("%d wakeups (%v)", rules, err)
	}
	s.play(t, 25*time.Minute, time.Minute)
	if got := s.times("lead"); !near(got, 21*time.Minute) {
		t.Errorf("lead woken at %v, want once after 21 minutes", got)
	}
}

// 48 hours of a queue: each issue starts 15 minutes after the one before it is done.
func TestHealthyProjectCostsNoRuns(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed", testutil.Cols{"is_leader_task": true, "squad_id": s.squad})
	queue := []string{s.work(t, "")}
	for range 38 {
		queue = append(queue, s.issue(t, "queued", testutil.Cols{"status": "backlog", "run_queued": true, "assignee_type": "squad", "assignee_id": s.squad,
			"run_after_issue_ids": testutil.Raw("ARRAY['" + queue[len(queue)-1] + "']::uuid[]")}))
	}
	s.ends = func(db.AgentTaskQueue) string { return "" } // the test ends the runs itself
	for i, issue := range queue {
		if i > 0 {
			s.Exec(t, "UPDATE issue SET status='in_progress', run_queued=false, run_after_issue_ids='{}' WHERE id=$1", issue)
		}
		run := s.watchFixture.run(t, issue, "running", testutil.Cols{"created_at": s.now, "started_at": s.now})
		s.seen[run] = true
		s.play(t, time.Hour, 5*time.Minute)
		s.Exec(t, "UPDATE agent_task_queue SET status='completed', completed_at=$2 WHERE id=$1", run, s.now)
		s.Exec(t, "UPDATE issue SET status='done' WHERE id=$1", issue)
		s.play(t, 15*time.Minute, 5*time.Minute)
	}
	if len(s.log) != 0 {
		t.Errorf("the watch acted on a healthy project: %v", s.log)
	}
}

func TestStalledProjectEscalates(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed")
	request := s.work(t, "completed", testutil.Cols{"is_leader_task": true, "squad_id": s.squad})
	s.play(t, 13*time.Hour, time.Minute)
	if got := s.times("lead"); !near(got, 21*time.Minute, 6*time.Hour+21*time.Minute, 12*time.Hour+21*time.Minute) {
		t.Errorf("lead woken at %v, want after 21m, 6h21m and 12h21m", got)
	}
	if got := s.times("notice"); len(got) == 0 || !near(got[:1], 2*time.Hour+time.Minute) {
		t.Errorf("a person was told at %v, want first after 2 hours", got)
	}
	before := len(s.times("notice"))
	s.play(t, 30*24*time.Hour, 30*time.Minute)
	if got := s.times("lead"); len(got) != 3 {
		t.Errorf("%d lead runs in 30 days, want 3 (request %s)", len(got), request)
	}
	got := s.times("notice")
	if n := len(got) - before; n < 5 || n > 8 {
		t.Errorf("%d reminders in 30 days: %v", n, got)
	}
	if last := got[len(got)-1]; last < 23*24*time.Hour {
		t.Errorf("the last reminder came after %v; reminders must go on until the project moves", last)
	}
}

// The lead runs the work again and it fails again.
func TestLeadThatNeverFixesIsBounded(t *testing.T) {
	s := newSimulation(t)
	issues := []string{}
	for range 8 {
		issues = append(issues, s.work(t, "failed", testutil.Cols{"failure_reason": "agent_error"}))
	}
	s.work(t, "completed", testutil.Cols{"is_leader_task": true, "squad_id": s.squad})
	n := 0
	s.ends = func(run db.AgentTaskQueue) string {
		var system string
		_ = s.Pool.QueryRow(context.Background(), "SELECT COALESCE(context->>'wakeup_system','') FROM agent_task_queue WHERE id=$1", run.ID).Scan(&system)
		if system != SystemRuleProjectWatch {
			return "failed"
		}
		s.watchFixture.run(t, issues[n%len(issues)], "queued", testutil.Cols{"created_at": s.now})
		n++
		return "completed"
	}
	s.play(t, 72*time.Hour, 5*time.Minute)
	leads := s.times("lead")
	for i := range leads {
		if i+6 < len(leads) && leads[i+6]-leads[i] < 24*time.Hour {
			t.Errorf("more than 6 lead runs within a day: %v", leads)
		}
	}
	if len(leads) > 8*3 || len(s.times("notice")) == 0 {
		t.Errorf("%d lead runs and %d notices", len(leads), len(s.times("notice")))
	}
	quietFrom := leads[len(leads)-1]
	s.play(t, 48*time.Hour, 30*time.Minute)
	if more := s.times("lead"); len(more) > 24 {
		t.Errorf("the lead is woken for ever: %d runs, the last before was at %v", len(more), quietFrom)
	}
}

func TestLeadFailingOnQuotaReachesAPerson(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed")
	s.ends = func(db.AgentTaskQueue) string { return "quota" }
	s.play(t, 5*time.Hour, time.Minute)
	if got := s.times("notice"); len(got) == 0 || got[0] > 2*time.Hour+30*time.Minute {
		t.Errorf("a person was told at %v, want within 2h30m; log %v", got, s.log)
	}
}

func TestTurningActionsOnDoesNotWakeOldWork(t *testing.T) {
	s := newSimulation(t)
	old := testutil.Cols{"created_at": testutil.Raw("now()-interval '9 days'"), "completed_at": testutil.Raw("now()-interval '8 days'")}
	for range 20 {
		issue := s.work(t, "completed", old)
		s.Exec(t, "UPDATE issue SET created_at=now()-interval '9 days' WHERE id=$1", issue)
		s.Exec(t, "UPDATE issue_status_transition SET created_at=now()-interval '9 days' WHERE issue_id=$1", issue)
	}
	s.play(t, 26*time.Hour, 5*time.Minute)
	if len(s.log) != 1 || s.log[0].what != "notice dormant" {
		t.Errorf("log = %v, want one notice about old work", s.log)
	}
	// Switching off and on again changes nothing.
	since := s.state(t).ActSince
	s.setAct(false)
	s.play(t, 10*time.Minute, 5*time.Minute)
	s.setAct(true)
	s.play(t, 10*time.Minute, 5*time.Minute)
	if got := s.state(t).ActSince; got != since || len(s.log) != 1 {
		t.Errorf("act_since moved from %v to %v; log %v", since.Time, got.Time, s.log)
	}
}

func TestInfraFailureIsRetriedBeforeTheLead(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "failed", testutil.Cols{"failure_reason": "timeout"})
	s.ends = func(run db.AgentTaskQueue) string {
		if !run.RetryOfTaskID.Valid {
			return "completed"
		}
		s.Exec(t, "UPDATE agent_task_queue SET status='failed', failure_reason='timeout', completed_at=$2 WHERE id=$1", run.ID, s.now)
		return ""
	}
	s.play(t, 4*time.Hour, time.Minute)
	retries, leads := s.times("retry"), s.times("lead")
	if len(retries) != 2 || retries[1]-retries[0] < watchHealGap || len(leads) == 0 || leads[0] < retries[1] {
		t.Errorf("log = %v, want two retries an hour apart and then the lead", s.log)
	}
}

func TestPauseBeforeActionCreatesNothing(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed")
	s.setAct(false)
	s.play(t, 25*time.Minute, time.Minute)
	s.setAct(true)
	p := s.toWatch(t)
	reading, err := s.s.evaluate(context.Background(), p, true)
	if err != nil {
		t.Fatal(err)
	}
	s.Exec(t, "UPDATE project SET status='paused' WHERE id=$1", s.project)
	if err := s.s.act(context.Background(), reading); err != nil {
		t.Fatal(err)
	}
	s.none(t, "the project was paused")
}

func (s *simulation) toWatch(t *testing.T) db.ListProjectsToWatchRow {
	t.Helper()
	rows, err := s.q.ListProjectsToWatch(context.Background(), db.ListProjectsToWatchParams{OnlyID: parseTestUUID(t, s.project), PageLimit: 1})
	if err != nil || len(rows) != 1 {
		t.Fatalf("%d projects (%v)", len(rows), err)
	}
	return rows[0]
}

func (s *simulation) leadRuns(t *testing.T) int {
	t.Helper()
	var n int
	if err := s.Pool.QueryRow(context.Background(), "SELECT count(*) FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id WHERE i.workspace_id=$1 AND t.context->>'wakeup_system'='project_watch'", s.WorkspaceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (s *simulation) none(t *testing.T, why string) {
	t.Helper()
	if runs, notices := s.leadRuns(t), len(s.notices(t)); runs != 0 || notices != 0 {
		t.Errorf("%d lead runs and %d notices although %s", runs, notices, why)
	}
}

func TestTwoServersActOnce(t *testing.T) {
	s := newSimulation(t)
	for range 3 {
		s.work(t, "completed")
	}
	s.setAct(false)
	s.play(t, 25*time.Minute, time.Minute)
	s.setAct(true)
	reading, err := s.s.evaluate(context.Background(), s.toWatch(t), true)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			other := &ProjectWatchService{Tasks: s.svc.TaskSvc, Now: s.s.Now}
			if err := other.act(context.Background(), reading); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := s.leadRuns(t); n != 1 {
		t.Errorf("%d lead runs from four servers, want 1", n)
	}
	for _, f := range s.findings(t) {
		if f.LeadWakes != 1 {
			t.Errorf("lead_wakes = %d", f.LeadWakes)
		}
	}
}

func TestActionRacingANewRun(t *testing.T) {
	s := newSimulation(t)
	issue := s.work(t, "completed")
	s.setAct(false)
	s.play(t, 25*time.Minute, time.Minute)
	s.setAct(true)
	reading, err := s.s.evaluate(context.Background(), s.toWatch(t), true)
	if err != nil {
		t.Fatal(err)
	}
	s.watchFixture.run(t, issue, "running", testutil.Cols{"started_at": testutil.Raw("now()+interval '1 hour'")})
	if err := s.s.act(context.Background(), reading); err != nil {
		t.Fatal(err)
	}
	s.none(t, "the issue runs again")
}

func TestActionRacingIssueDeletion(t *testing.T) {
	s := newSimulation(t)
	issue := s.work(t, "completed")
	s.setAct(false)
	s.play(t, 25*time.Minute, time.Minute)
	s.setAct(true)
	reading, err := s.s.evaluate(context.Background(), s.toWatch(t), true)
	if err != nil {
		t.Fatal(err)
	}
	s.Exec(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", issue)
	s.Exec(t, "DELETE FROM project_watch_finding WHERE issue_id=$1", issue)
	s.Exec(t, "DELETE FROM issue WHERE id=$1", issue)
	if err := s.s.act(context.Background(), reading); err != nil {
		t.Error(err)
	}
	s.none(t, "the issue is gone")
}

func TestActFlagOffOnlyRecords(t *testing.T) {
	s := newSimulation(t)
	s.setAct(false)
	s.work(t, "completed")
	s.play(t, 8*time.Hour, 5*time.Minute)
	s.one(t, watchRunEndedOpen, true)
	s.none(t, "actions are off")
	if s.state(t).ActSince.Valid {
		t.Error("act_since is set while actions are off")
	}
}

// An ordinary enqueue takes the agent first and then the owner rows. The watch takes the
// same rows on the same agent and issue at the same time.
func TestWakeLeadDoesNotDeadlockWithEnqueue(t *testing.T) {
	s := newSimulation(t)
	issue := s.work(t, "completed")
	s.setAct(false)
	s.play(t, 25*time.Minute, time.Minute)
	s.setAct(true)
	ctx := context.Background()
	reading, err := s.s.evaluate(ctx, s.toWatch(t), true)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT id FROM agent WHERE id=$1 FOR UPDATE", s.lead); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.s.act(ctx, reading) }()
	time.Sleep(20 * time.Millisecond) // the watch waits for the agent row now
	_, err = tx.Exec(ctx, "SELECT lock_task_owner_rows($1, $2, (SELECT runtime_id FROM agent WHERE id=$1))", s.lead, issue)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		t.Fatalf("the enqueue lost: %s %s", pgErr.Code, pgErr.Message)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := s.leadRuns(t); n != 0 {
		t.Errorf("%d lead runs while the agent row was held", n)
	}
	s.play(t, time.Minute, time.Minute)
	if n := s.leadRuns(t); n != 1 {
		t.Errorf("%d lead runs at the next reading, want 1", n)
	}
}

// A run of the watch on the stalled issue does not make it the request, which would be fine
// while other work of the project moves.
func TestLeadRunDoesNotHideTheStallBehindOtherWork(t *testing.T) {
	s := newSimulation(t)
	stuck := s.work(t, "completed")
	other := s.issue(t, "other work")
	run := s.watchFixture.run(t, other, "running", testutil.Cols{"created_at": s.now, "started_at": s.now})
	s.seen[run] = true
	s.ends = func(task db.AgentTaskQueue) string {
		if util.UUIDToString(task.ID) == run {
			return ""
		}
		return "completed"
	}
	s.play(t, 7*time.Hour, 5*time.Minute)
	if got := s.times("lead"); len(got) != 2 {
		t.Errorf("lead woken at %v, want twice; the stall of %s is hidden", got, stuck)
	}
	if got := s.times("notice"); len(got) == 0 {
		t.Error("nobody was told after the second run of the lead")
	}
}

// An action that never succeeds is a stall nobody works on, so it is reported like a
// project that cannot be read.
func TestFailingActionsAreReported(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed")
	s.play(t, 5*time.Minute, time.Minute)
	name := "watch_test_" + strings.ReplaceAll(s.project, "-", "")
	s.Exec(t, "CREATE FUNCTION "+name+"() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no run today'; END $$")
	s.Cleanup(t, "DROP FUNCTION IF EXISTS "+name+"() CASCADE")
	s.Exec(t, "CREATE TRIGGER "+name+" BEFORE INSERT ON agent_task_queue FOR EACH ROW WHEN (NEW.agent_id = '"+s.lead+"') EXECUTE FUNCTION "+name+"()")
	for range 50 {
		s.now = s.now.Add(time.Minute)
		s.s.read(context.Background(), s.toWatch(t))
	}
	if w := s.state(t); !w.ErrorSince.Valid || !ProjectWatchStopped(w, s.now) {
		t.Errorf("error_since set %v: the project reads as watched", w.ErrorSince.Valid)
	}
	if rows := s.notices(t); len(rows) != 1 || rows[0].Details.Reason != watchReasonFailing {
		t.Errorf("notices = %+v, want one about the watch", rows)
	}
	s.Exec(t, "DROP TRIGGER "+name+" ON agent_task_queue")
	s.now = s.now.Add(time.Minute)
	s.s.read(context.Background(), s.toWatch(t))
	if w := s.state(t); w.ErrorSince.Valid || s.leadRuns(t) != 1 {
		t.Errorf("error_since set %v, %d lead runs after the failure ended", w.ErrorSince.Valid, s.leadRuns(t))
	}
}

// Work that nobody was given waits for a person. The lead does not hear of it, and the
// person only now and then.
func TestUnassignedWorkOnlyRemindsAPerson(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "completed", testutil.Cols{"is_leader_task": true, "squad_id": s.squad})
	for range 5 {
		s.issue(t, "later", testutil.Cols{"status": "todo", "assignee_type": nil, "assignee_id": nil})
	}
	s.play(t, 30*24*time.Hour, 30*time.Minute)
	if got := s.times("lead"); len(got) != 0 {
		t.Errorf("lead woken at %v for work nobody was given", got)
	}
	got := s.times("notice person_wait")
	if len(got) != len(s.log) || len(got) < 4 || len(got) > 8 || got[0] < 24*time.Hour || got[1]-got[0] < watchNoticePerson {
		t.Errorf("log = %v, want only sparse reminders from the second day", s.log)
	}
}
