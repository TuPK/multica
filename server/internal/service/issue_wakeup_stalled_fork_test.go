package service

import (
	"context"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5/pgtype"
)

type stalledFixture struct {
	principalFixture
	s       *IssueWakeupService
	rule    pgtype.UUID // the issue that carries the rule
	project string
	agent   string
}

func newStalledFixture(t *testing.T) stalledFixture {
	t.Helper()
	f, s, rule, agent := conditionFixture(t)
	project := f.Project(t, "stalled")
	f.Exec(t, "UPDATE issue SET project_id=$2 WHERE id=$1", rule, project)
	return stalledFixture{principalFixture: f, s: s, rule: rule, project: project, agent: agent}
}

// idle adds an issue in the rule's project that nobody touched for an hour.
func (f stalledFixture) idle(t *testing.T, status string) string {
	t.Helper()
	id := f.Issue(t, "idle "+status, testutil.Cols{"project_id": f.project, "status": status, "updated_at": testutil.Raw("now() - interval '1 hour'")})
	f.Cleanup(t, "DELETE FROM issue_wakeup WHERE issue_id=$1", id)
	return id
}

func (f stalledFixture) run(t *testing.T, issue, status string, minutesAgo int) {
	t.Helper()
	var runtime string
	f.QueryRow(t, "SELECT runtime_id::text FROM agent WHERE id=$1", f.agent).Scan(&runtime)
	task := f.Task(t, f.agent, testutil.Cols{"issue_id": issue, "runtime_id": runtime, "status": status})
	if status == "completed" {
		f.Exec(t, "UPDATE agent_task_queue SET completed_at=now()-make_interval(mins=>$2) WHERE id=$1", task, minutesAgo)
	}
}

func (f stalledFixture) evaluate(t *testing.T) (bool, string, map[string]any) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	met, fingerprint, observed, err := f.s.evaluateCondition(ctx, tx, f.q.WithTx(tx), db.IssueWakeup{
		IssueID: f.rule, WorkspaceID: parseTestUUID(t, f.WorkspaceID),
		Condition: []byte(`{"type":"stalled","idle_minutes":20}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return met, fingerprint, observed
}

func (f stalledFixture) wantQuiet(t *testing.T) {
	t.Helper()
	if met, fingerprint, observed := f.evaluate(t); met {
		t.Fatalf("stalled = %q %v, want nothing", fingerprint, observed)
	}
}

func TestStalledIgnoresBacklogNeverRun(t *testing.T) {
	f := newStalledFixture(t)
	f.idle(t, "backlog")
	f.idle(t, "done")
	f.wantQuiet(t)
}

func TestStalledIgnoresIssueWaitingOnOpenBlocker(t *testing.T) {
	f := newStalledFixture(t)
	waiting := f.idle(t, "in_progress")
	blocker := f.idle(t, "backlog")
	f.InsertNoID(t, "issue_blocker", testutil.Cols{"workspace_id": f.WorkspaceID, "issue_id": waiting, "blocker_issue_id": blocker, "created_by_type": "member", "created_by_id": f.UserID},
		"issue_id=$1", waiting)
	// The platform's own wait rule would exclude the issue too.
	f.Exec(t, "DELETE FROM issue_wakeup WHERE issue_id=$1", waiting)
	f.wantQuiet(t)
}

func TestStalledIgnoresIssueWithActiveTask(t *testing.T) {
	f := newStalledFixture(t)
	f.run(t, f.idle(t, "in_progress"), "queued", 0)
	f.wantQuiet(t)
}

func TestStalledIgnoresIssueWithEnabledWakeup(t *testing.T) {
	f := newStalledFixture(t)
	issue := f.idle(t, "in_progress")
	wakeCreate(t, f.principalFixture, f.s, parseTestUUID(t, issue), WakeupInput{AgentID: f.agent, Kind: "event", EventTypes: []string{"comment.created"}, Instruction: "wait"})
	f.Exec(t, "UPDATE issue SET updated_at=now()-interval '1 hour' WHERE id=$1", issue)
	f.wantQuiet(t)
}

func TestStalledFindsStartedIssueIdlePastThreshold(t *testing.T) {
	f := newStalledFixture(t)
	issue := f.idle(t, "in_progress")
	f.run(t, issue, "completed", 30)
	met, fingerprint, observed := f.evaluate(t)
	if !met || fingerprint != util.UUIDToString(parseTestUUID(t, issue)) {
		t.Fatalf("met=%v fingerprint=%q, want the idle issue %s", met, fingerprint, issue)
	}
	list, _ := observed["stalled"].([]map[string]any)
	if observed["total"] != 1 || len(list) != 1 || list[0]["status"] != "in_progress" || list[0]["identifier"] == "" || list[0]["idle_minutes"].(int) < 29 {
		t.Fatalf("observation = %v", observed)
	}
}

func TestStalledFindsUnstartedIssueThatAlreadyRan(t *testing.T) {
	f := newStalledFixture(t)
	f.run(t, f.idle(t, "todo"), "completed", 30)
	if met, _, _ := f.evaluate(t); !met {
		t.Fatal("a todo issue whose run ended is stalled")
	}
}

func TestStalledRespectsIdleMinutes(t *testing.T) {
	f := newStalledFixture(t)
	f.run(t, f.idle(t, "in_progress"), "completed", 10)
	f.wantQuiet(t)
}

func TestStalledFingerprintChangesWhenSetChanges(t *testing.T) {
	f := newStalledFixture(t)
	f.idle(t, "in_progress")
	_, first, _ := f.evaluate(t)
	f.idle(t, "in_review")
	_, second, _ := f.evaluate(t)
	if first == "" || first == second || len(strings.Split(second, ",")) != 2 {
		t.Fatalf("fingerprints %q then %q", first, second)
	}
}

func TestStalledRuleWakesOncePerStalledSet(t *testing.T) {
	f := newStalledFixture(t)
	f.idle(t, "in_progress")
	w := wakeCreate(t, f.principalFixture, f.s, f.rule, WakeupInput{AgentID: f.agent, Kind: "event", Mode: "continuous", Instruction: "Follow Stalls",
		Condition: condition(t, map[string]any{"type": "stalled"})})
	wakeTick(t, f.principalFixture, f.s, w.ID)
	f.Exec(t, "UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE context->>'wakeup_id'=$1", util.UUIDToString(w.ID))
	wakeTick(t, f.principalFixture, f.s, w.ID)
	if n := wakeRuns(t, f.principalFixture, w.ID); n != 1 {
		t.Fatalf("an unchanged stall started %d runs, want 1", n)
	}
}

func (f stalledFixture) validate(t *testing.T, raw string) (string, error) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	issue, err := f.q.WithTx(tx).GetIssue(ctx, f.rule)
	if err != nil {
		t.Fatal(err)
	}
	normalized, events, err := validateCondition(ctx, tx, issue, parseTestUUID(t, f.UserID), []byte(raw))
	if len(events) != 0 {
		t.Fatalf("stalled is poll only, got events %v", events)
	}
	return string(normalized), err
}

func TestStalledValidationNeedsProject(t *testing.T) {
	f := newStalledFixture(t)
	f.Exec(t, "UPDATE issue SET project_id=NULL WHERE id=$1", f.rule)
	if _, err := f.validate(t, `{"type":"stalled"}`); err == nil || !strings.Contains(err.Error(), "stalled needs an issue in a project") {
		t.Fatalf("err = %v", err)
	}
}

func TestStalledValidationBounds(t *testing.T) {
	f := newStalledFixture(t)
	for _, raw := range []string{`{"type":"stalled","idle_minutes":4}`, `{"type":"stalled","idle_minutes":1441}`} {
		if _, err := f.validate(t, raw); err == nil {
			t.Fatalf("%s was accepted", raw)
		}
	}
	for raw, want := range map[string]string{
		`{"type":"stalled"}`:                     `{"type":"stalled","idle_minutes":20}`,
		`{"type":"stalled","idle_minutes":0}`:    `{"type":"stalled","idle_minutes":20}`,
		`{"type":"stalled","idle_minutes":1440}`: `{"type":"stalled","idle_minutes":1440}`,
	} {
		if got, err := f.validate(t, raw); err != nil || got != want {
			t.Fatalf("%s normalized to %s (%v), want %s", raw, got, err, want)
		}
	}
}
