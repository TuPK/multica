package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// shadow puts a shadow run of the lead in the queue of the issue, where it may stay for
// ever. It is not work on the issue, and it takes the only place in that queue.
func (s *simulation) shadow(t *testing.T, issue string) {
	t.Helper()
	run := s.watchFixture.run(t, issue, "queued", testutil.Cols{"agent_id": s.lead, "context": testutil.Raw(`'{"durable_kind":"shadow"}'::jsonb`)})
	s.seen[run] = true
	s.ends = func(task db.AgentTaskQueue) string {
		if util.UUIDToString(task.ID) == run {
			return ""
		}
		return "completed"
	}
}

func TestRefusedRepairGoesToTheLead(t *testing.T) {
	s := newSimulation(t)
	issue := s.work(t, "failed", testutil.Cols{"failure_reason": "timeout"})
	s.shadow(t, issue)
	s.work(t, "completed", testutil.Cols{"is_leader_task": true, "squad_id": s.squad})
	s.play(t, 40*time.Minute, time.Minute)
	if got := s.times("lead"); len(got) != 1 || got[0] < 25*time.Minute {
		t.Errorf("lead woken at %v, want once, after the repair was refused for a while; log %v", got, s.log)
	}
	s.play(t, 5*time.Hour, time.Minute)
	if got := s.times("lead"); len(got) != 1 {
		t.Errorf("lead woken at %v, want no second run before the reminder", got)
	}
}

func TestFailingRepairGoesToTheLead(t *testing.T) {
	s := newSimulation(t)
	s.work(t, "failed", testutil.Cols{"failure_reason": "timeout"})
	name := "watch_test_" + strings.ReplaceAll(s.project, "-", "")
	s.Exec(t, "CREATE FUNCTION "+name+"() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no retry today'; END $$")
	s.Cleanup(t, "DROP FUNCTION IF EXISTS "+name+"() CASCADE")
	s.Exec(t, "CREATE TRIGGER "+name+" BEFORE INSERT ON agent_task_queue FOR EACH ROW WHEN (NEW.agent_id = '"+s.lead+"' AND NEW.retry_of_task_id IS NOT NULL) EXECUTE FUNCTION "+name+"()")
	for range 40 {
		s.now = s.now.Add(time.Minute)
		s.s.read(context.Background(), s.toWatch(t))
	}
	if n := s.leadRuns(t); n != 1 {
		t.Errorf("%d lead runs, want 1 after the repair kept failing", n)
	}
}

// After a restart the runtimes look offline until they report again, and overdue runs and
// wakeups have not started yet.
func TestRestartWaitsBeforeActing(t *testing.T) {
	for name, down := range map[string]time.Duration{"a deployment": time.Minute, "an outage": 3 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			s := newSimulation(t)
			s.work(t, "completed")
			s.setAct(false)
			s.play(t, 25*time.Minute, time.Minute)
			s.setAct(true)
			s.s = &ProjectWatchService{Tasks: s.s.Tasks, Now: s.s.Now}
			s.now = s.now.Add(down)
			s.Exec(t, "UPDATE agent_runtime SET last_seen_at=now()-interval '1 day' WHERE workspace_id=$1", s.WorkspaceID)
			s.play(t, 3*time.Minute, time.Minute)
			s.none(t, "the server has just started")
			s.one(t, watchRunEndedOpen, true)
			s.Exec(t, "UPDATE agent_runtime SET last_seen_at=now()+interval '1 year' WHERE workspace_id=$1", s.WorkspaceID)
			s.play(t, 5*time.Minute, time.Minute)
			if runs := s.leadRuns(t); runs != 1 {
				t.Errorf("%d lead runs once the server has settled, want 1", runs)
			}
			for _, n := range s.notices(t) {
				if n.Details.Reason == watchReasonLeadBlocked {
					t.Error("a person was told that the lead cannot run")
				}
			}
		})
	}
}
