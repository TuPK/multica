package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// A reopened issue settles as a fail, and its agent is counted once in the lessons table, with what
// the verifier said and the publish pass still to do.
func TestReopenedOutcomeRecordsOneLesson(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	agent := f.Agent(t, "lesson doer", "")
	issue := outcomeIssue(t, f, "todo")
	f.Exec(t, `UPDATE issue SET assignee_type = 'agent', assignee_id = $1 WHERE id = $2`, agent, issue)
	f.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, issue)
	runOutcomeJob(t, svc)
	f.Exec(t, `UPDATE issue SET status = 'todo' WHERE id = $1`, issue)
	runOutcomeJob(t, svc)
	if _, err := svc.Settle(context.Background(), time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	var verdict, cause, name string
	var occurrences int
	var published bool
	f.QueryRow(t, `SELECT verdict, fail_cause, agent_name, occurrences, published_at IS NOT NULL
		FROM agent_lesson WHERE workspace_id = $1 AND agent_id = $2`, f.WorkspaceID, agent).
		Scan(&verdict, &cause, &name, &occurrences, &published)
	if verdict != "fail" || cause != "reopened" || name != "lesson doer" {
		t.Fatalf("lesson = %s/%s by %q, want a reopened fail by the agent", verdict, cause, name)
	}
	if occurrences != 1 || published {
		t.Fatalf("occurrences %d published %v, want 1 and not yet published", occurrences, published)
	}
}

// A member's outcome has no agent to learn from, so no lesson row is written.
func TestMemberOutcomeRecordsNoLesson(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	issue := outcomeIssue(t, f, "todo")
	f.Exec(t, `UPDATE issue SET assignee_type = 'member', assignee_id = $1 WHERE id = $2`, f.UserID, issue)
	f.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, issue)
	runOutcomeJob(t, svc)
	f.Exec(t, `UPDATE issue SET status = 'todo' WHERE id = $1`, issue)
	runOutcomeJob(t, svc)
	if _, err := svc.Settle(context.Background(), time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := f.Count(t, `SELECT count(*) FROM agent_lesson WHERE workspace_id = $1`, f.WorkspaceID); n != 0 {
		t.Fatalf("member outcome recorded %d lessons, want none", n)
	}
}

// The same kind of failure, whatever the order of its checks, is one pattern and one base entry.
func TestLessonPatternIgnoresCheckOrder(t *testing.T) {
	a := AgentLesson{WorkClass: "general", Verdict: "fail", FailCause: "criteria", FailedChecks: []string{"b", "a"}}
	b := AgentLesson{WorkClass: "general", Verdict: "fail", FailCause: "criteria", FailedChecks: []string{"a", "b"}}
	if a.PatternKey() != b.PatternKey() {
		t.Fatalf("pattern keys differ by check order: %q vs %q", a.PatternKey(), b.PatternKey())
	}
	if LessonIdempotencyKey(a.PatternKey()) != LessonIdempotencyKey(b.PatternKey()) {
		t.Fatal("base keys differ for the same pattern")
	}
	c := AgentLesson{WorkClass: "general", Verdict: "fail", FailCause: "criteria", FailedChecks: []string{"a"}}
	if a.PatternKey() == c.PatternKey() {
		t.Fatal("a different set of failed checks shares a pattern")
	}
}

// The lesson's opening section is what to do instead, with the verifier's note under it, because a run
// reads only the first few hundred characters of a passage.
func TestLessonMarkdownLeadsWithWhatToDoInstead(t *testing.T) {
	l := AgentLesson{
		AgentName:    "doer",
		IssueTitle:   "Write the spec",
		WorkClass:    "general",
		Verdict:      "fail",
		FailCause:    "criteria",
		FailedChecks: []string{"tests pass"},
		Misses:       []LessonMiss{{Criterion: "tests pass", Note: "the parser test is missing"}},
		SettledAt:    time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
	}
	md := l.Markdown()
	if i, j := strings.Index(md, "## What to do instead"), strings.Index(md, "## Situation"); i < 0 || j < 0 || i > j {
		t.Fatalf("what to do instead must come before the situation:\n%s", md)
	}
	if !strings.Contains(md, "Before reporting done, meet: tests pass") || !strings.Contains(md, "Verifier said: the parser test is missing") {
		t.Fatalf("the criterion and the verifier's note must both be in the lesson:\n%s", md)
	}
	if !strings.Contains(md, "Done by: doer") {
		t.Fatalf("the lesson must name the agent who did the work:\n%s", md)
	}
}

// The stored misses read back to the same criteria and notes they were written from.
func TestParseLessonMissesRoundTrips(t *testing.T) {
	stored := "- Tests pass (verifier: the parser test is missing)\n- Docs updated"
	got := parseLessonMisses(stored)
	want := []LessonMiss{{Criterion: "Tests pass", Note: "the parser test is missing"}, {Criterion: "Docs updated"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("parseLessonMisses = %+v, want %+v", got, want)
	}
}

// A lesson that cannot be recorded is rolled back to its savepoint, and the settling transaction goes
// on: the verdict is never lost to a lesson.
func TestLessonFailureNeverAbortsTheVerdict(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	ctx := context.Background()
	tx, err := svc.TxStarter.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	o := db.WorkOutcome{
		ID:          dbid.NewV7(),
		WorkspaceID: util.MustParseUUID(f.WorkspaceID),
		IssueID:     dbid.NewV7(), // no such issue: reading it fails inside the savepoint
		AgentID:     util.MustParseUUID(f.Agent(t, "doer", "")),
	}
	svc.countLessonInSavepoint(ctx, tx, o, VerdictResult{Verdict: "fail", FailCause: "criteria"}, nil)
	var one int
	if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
		t.Fatalf("the settling transaction was aborted by the lesson: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit after a failed lesson: %v", err)
	}
}
