package service

import (
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

func newStalledWatchFixture(t *testing.T, act bool) stalledFixture {
	t.Helper()
	f := newStalledFixture(t)
	flags := featureflag.NewStaticProvider()
	flags.Set(featureflags.ProjectWatch, featureflag.Rule{Default: true})
	flags.Set(featureflags.ProjectWatchAct, featureflag.Rule{Default: act})
	f.s.Tasks.FeatureFlags = featureflag.NewService(flags)
	f.InsertNoID(t, "project_watch", testutil.Cols{"project_id": f.project, "workspace_id": f.WorkspaceID, "state": "stalled", "evaluated_at": testutil.Raw("now()")},
		"project_id=$1", f.project)
	return f
}

// finding records a finding of an issue that was confirmed ago.
func (f stalledFixture) finding(t *testing.T, issue, kind, state string, ago time.Duration) string {
	t.Helper()
	id := f.Insert(t, "project_watch_finding", testutil.Cols{
		"id": testutil.Raw("gen_random_uuid()"), "workspace_id": f.WorkspaceID, "project_id": f.project, "issue_id": issue, "kind": kind,
		"detail":        testutil.Raw(`'{"state":"` + state + `","behind":2}'::jsonb`),
		"first_seen_at": time.Now().Add(-ago - watchGrace), "confirmed_at": time.Now().Add(-ago),
	})
	return id
}

func (f stalledFixture) watchRule(t *testing.T) (db.IssueWakeup, func(int, string)) {
	t.Helper()
	w := wakeCreate(t, f.principalFixture, f.s, f.rule, WakeupInput{AgentID: f.agent, Kind: "event", Mode: "continuous", Instruction: "Follow stalls",
		Condition: condition(t, map[string]any{"type": "stalled"})})
	return w, func(want int, when string) {
		t.Helper()
		wakeTick(t, f.principalFixture, f.s, w.ID)
		if n := wakeRuns(t, f.principalFixture, w.ID); n != want {
			t.Fatalf("%s: %d runs, want %d", when, n, want)
		}
		f.Exec(t, "UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE context->>'wakeup_id'=$1", util.UUIDToString(w.ID))
	}
}

func TestStalledRuleRemindsAfterSixHours(t *testing.T) {
	f := newStalledWatchFixture(t, false)
	id := f.finding(t, f.idle(t, "in_progress"), "run_failed", "stalled", 0)
	_, tick := f.watchRule(t)
	for _, step := range []struct {
		after time.Duration
		runs  int
	}{{0, 1}, {5*time.Hour + 59*time.Minute, 1}, {6 * time.Hour, 2}, {7 * time.Hour, 2}, {12 * time.Hour, 3}, {48 * time.Hour, 3}} {
		f.Exec(t, "UPDATE project_watch_finding SET confirmed_at=$2 WHERE id=$1", id, time.Now().Add(-step.after))
		tick(step.runs, step.after.String())
	}
}

// One issue that got going again is no news about the others.
func TestStalledRuleSilentWhenSetShrinks(t *testing.T) {
	f := newStalledWatchFixture(t, false)
	first := f.finding(t, f.idle(t, "in_progress"), "run_failed", "stalled", 7*time.Hour)
	f.finding(t, f.idle(t, "in_progress"), "no_runner", "stalled", time.Hour)
	_, tick := f.watchRule(t)
	tick(1, "two issues stand still")
	f.Exec(t, "UPDATE project_watch_finding SET resolved_at=now() WHERE id=$1", first)
	tick(1, "one of them moves")
	f.finding(t, f.idle(t, "todo"), "run_failed", "stalled", 0)
	tick(2, "another issue stands still")
}

func TestStalledRuleReadsFindings(t *testing.T) {
	f := newStalledWatchFixture(t, false)
	// The old query would report this issue; the watch did not.
	f.idle(t, "in_progress")
	f.wantQuiet(t)
	young := f.finding(t, f.idle(t, "in_progress"), "run_failed", "stalled", 0)
	f.Exec(t, "UPDATE project_watch_finding SET confirmed_at=NULL WHERE id=$1", young)
	f.wantQuiet(t)
	f.Exec(t, "UPDATE project_watch_finding SET confirmed_at=now() WHERE id=$1", young)
	_, _, observed := f.evaluate(t)
	list, _ := observed["stalled"].([]map[string]any)
	if observed["total"] != 1 || len(list) != 1 || list[0]["reason"] != "run_failed" || list[0]["behind"] != 2 ||
		list[0]["identifier"] == "" || list[0]["status"] != "in_progress" || list[0]["idle_minutes"] != 20 {
		t.Fatalf("observation = %v", observed)
	}
}

func TestStalledRuleIgnoresPersonWaits(t *testing.T) {
	f := newStalledWatchFixture(t, false)
	f.finding(t, f.idle(t, "blocked"), "person_assigned", "person", time.Hour)
	f.wantQuiet(t)
}

// serverUp makes the rule see a server that started ago.
func serverUp(t *testing.T, ago time.Duration) {
	t.Helper()
	before := watchProcessStart
	watchProcessStart = time.Now().Add(-ago)
	t.Cleanup(func() { watchProcessStart = before })
}

func TestStalledRuleFallsBackWhenWatchIsStale(t *testing.T) {
	serverUp(t, time.Hour)
	f := newStalledWatchFixture(t, false)
	f.idle(t, "in_progress")
	f.Exec(t, "UPDATE project_watch SET evaluated_at=now()-interval '11 minutes' WHERE project_id=$1", f.project)
	if met, _, _ := f.evaluate(t); !met {
		t.Fatal("nothing watches the project: the watch is stale and the old query did not run")
	}
}

func TestStalledRuleSilentWhenPlatformActs(t *testing.T) {
	f := newStalledWatchFixture(t, true)
	f.finding(t, f.idle(t, "in_progress"), "run_failed", "stalled", time.Hour)
	f.wantQuiet(t)
}

// A server that comes back reads old findings first. The leads wait for a fresh reading.
func TestStalledRuleQuietUntilTheWatchReadsAfterRestart(t *testing.T) {
	f := newStalledWatchFixture(t, false)
	issue := f.idle(t, "in_progress")
	f.finding(t, issue, "run_failed", "stalled", 0)
	_, tick := f.watchRule(t)
	tick(1, "the issue stands still")
	serverUp(t, time.Minute)
	f.idle(t, "in_progress")
	f.Exec(t, "UPDATE project_watch SET evaluated_at=now()-interval '3 hours' WHERE project_id=$1", f.project)
	tick(1, "right after the restart")
	f.Exec(t, "UPDATE project_watch SET evaluated_at=now() WHERE project_id=$1", f.project)
	tick(1, "the watch reads the same stall again")
}

// Changing between the watch and the old query is no news about the same issue.
func TestStalledRuleKeepsStateAcrossFallback(t *testing.T) {
	serverUp(t, time.Hour)
	f := newStalledWatchFixture(t, false)
	f.finding(t, f.idle(t, "in_progress"), "run_failed", "stalled", 0)
	_, tick := f.watchRule(t)
	tick(1, "the watch finds it")
	f.Exec(t, "UPDATE project_watch SET evaluated_at=now()-interval '11 minutes' WHERE project_id=$1", f.project)
	tick(1, "the old query finds it")
	f.Exec(t, "UPDATE project_watch SET evaluated_at=now() WHERE project_id=$1", f.project)
	tick(1, "the watch finds it again")
}

func TestStalledRuleFallsBackWhenEveryReadFails(t *testing.T) {
	serverUp(t, time.Hour)
	f := newStalledWatchFixture(t, false)
	f.idle(t, "in_progress")
	f.Exec(t, "UPDATE project_watch SET last_error='x', error_since=now()-interval '11 minutes' WHERE project_id=$1", f.project)
	if met, _, _ := f.evaluate(t); !met {
		t.Fatal("the watch has failed for 11 minutes and nothing looks at the project")
	}
}

func TestStalledRuleForgetsIssueThatLeftTheProject(t *testing.T) {
	f := newStalledWatchFixture(t, false)
	issue := f.idle(t, "in_progress")
	f.finding(t, issue, "run_failed", "stalled", 0)
	f.Exec(t, "UPDATE issue SET project_id=$2 WHERE id=$1", issue, f.Project(t, "other"))
	f.wantQuiet(t)
}
