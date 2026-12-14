package service

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util"
)

// recordingLessons keeps the lessons an outcome service writes.
type recordingLessons struct {
	lessons []AgentLesson
}

func (r *recordingLessons) WriteAgentLesson(_ context.Context, _ pgtype.UUID, lesson AgentLesson) error {
	r.lessons = append(r.lessons, lesson)
	return nil
}

// A reopened issue settles as a fail, and its agent gets one lesson in the knowledge base, with no
// issue filed for it.
func TestReopenedOutcomeWritesOneLesson(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	rec := &recordingLessons{}
	svc.Lessons = rec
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

	var got []AgentLesson
	for _, l := range rec.lessons {
		if util.UUIDToString(l.WorkspaceID) == f.WorkspaceID {
			got = append(got, l)
		}
	}
	if len(got) != 1 {
		t.Fatalf("lessons written = %d, want one", len(got))
	}
	l := got[0]
	if l.Verdict != "fail" || l.FailCause != "reopened" || util.UUIDToString(l.AgentID) != agent {
		t.Fatalf("lesson = %+v, want a reopened fail under the agent", l)
	}
	if l.IssueTitle == "" || l.WorkClass == "" {
		t.Fatalf("lesson = %+v, want the issue title and kind of work", l)
	}
}

// A member's outcome has no seat to learn from, so nothing is written.
func TestMemberOutcomeWritesNoLesson(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	rec := &recordingLessons{}
	svc.Lessons = rec
	issue := outcomeIssue(t, f, "todo")
	f.Exec(t, `UPDATE issue SET assignee_type = 'member', assignee_id = $1 WHERE id = $2`, f.UserID, issue)
	f.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, issue)
	runOutcomeJob(t, svc)
	f.Exec(t, `UPDATE issue SET status = 'todo' WHERE id = $1`, issue)
	runOutcomeJob(t, svc)
	if _, err := svc.Settle(context.Background(), time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, l := range rec.lessons {
		if util.UUIDToString(l.WorkspaceID) == f.WorkspaceID {
			t.Fatalf("member outcome wrote a lesson: %+v", l)
		}
	}
}

// The same kind of failure, whatever the order of its checks, is one pattern and one entry.
func TestLessonPatternIgnoresCheckOrder(t *testing.T) {
	agent := pgtype.UUID{Valid: true}
	a := AgentLesson{WorkClass: "general", Verdict: "fail", FailCause: "criteria", FailedChecks: []string{"b", "a"}}
	b := AgentLesson{WorkClass: "general", Verdict: "fail", FailCause: "criteria", FailedChecks: []string{"a", "b"}}
	if a.Pattern() != b.Pattern() {
		t.Fatalf("patterns differ by check order: %q vs %q", a.Pattern(), b.Pattern())
	}
	if LessonIdempotencyKey(agent, a.Pattern()) != LessonIdempotencyKey(agent, b.Pattern()) {
		t.Fatal("idempotency keys differ for the same pattern")
	}
	c := AgentLesson{WorkClass: "general", Verdict: "fail", FailCause: "criteria", FailedChecks: []string{"a"}}
	if a.Pattern() == c.Pattern() {
		t.Fatal("a different set of failed checks shares a pattern")
	}
}
