package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// lessonOf is a lesson of one agent for one kind of failure.
func lessonOf(e *knowledgeEnv, checks ...string) AgentLesson {
	return AgentLesson{
		WorkspaceID:  e.ws,
		AgentID:      util.MustParseUUID(e.liveAgent),
		AgentName:    "doer",
		OutcomeID:    dbid.NewV7(),
		IssueTitle:   "Write the spec",
		WorkClass:    "general",
		Verdict:      "fail",
		FailCause:    "criteria",
		FailedChecks: checks,
		SettledAt:    time.Now(),
	}
}

// A repeated failure keeps one row with a count, and the publish pass makes one base entry for the kind
// of failure, however many agents hit it. A different failure of the same agent is a second kind.
func TestAgentLessonRepeatsCountOnceAndPublishOnce(t *testing.T) {
	e := newKnowledgeEnv(t)
	if _, err := e.enable(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := lessonOf(e, "tests pass")
	for range 2 {
		if err := recordAgentLesson(ctx, e.q, lessonOf(e, "tests pass")); err != nil {
			t.Fatalf("record lesson: %v", err)
		}
	}
	if err := recordAgentLesson(ctx, e.q, lessonOf(e, "tests pass", "docs updated")); err != nil {
		t.Fatalf("record second kind: %v", err)
	}

	rows, err := e.q.ListAgentLessons(ctx, db.ListAgentLessonsParams{WorkspaceID: e.ws, AgentID: util.MustParseUUID(e.liveAgent), RowLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Occurrences != 2 || rows[1].Occurrences != 1 {
		t.Fatalf("kinds = %+v, want two kinds with 2 and 1 occurrences", rows)
	}

	if _, err := e.svc.PublishPendingLessons(ctx, 10000); err != nil {
		t.Fatalf("publish: %v", err)
	}
	var entries int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_link WHERE workspace_id = $1 AND idempotency_key = $2`,
		e.ws, LessonIdempotencyKey(first.PatternKey())).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Errorf("base entries for the repeated failure = %d, want 1", entries)
	}
	var pending int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM agent_lesson WHERE workspace_id = $1 AND published_at IS NULL`, e.ws).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Errorf("lessons still unpublished = %d, want 0", pending)
	}
}

// Two agents that hit the same kind of failure share one base entry: the squad learns it once.
func TestSharedFailureIsOneBaseEntryAcrossAgents(t *testing.T) {
	e := newKnowledgeEnv(t)
	if _, err := e.enable(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a := lessonOf(e, "tests pass")
	b := lessonOf(e, "tests pass")
	b.AgentID = dbid.NewV7()
	for _, l := range []AgentLesson{a, b} {
		if err := recordAgentLesson(ctx, e.q, l); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.PublishPendingLessons(ctx, 10000); err != nil {
		t.Fatal(err)
	}
	var entries int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_link WHERE workspace_id = $1 AND idempotency_key = $2`,
		e.ws, LessonIdempotencyKey(a.PatternKey())).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Errorf("base entries = %d, want one shared entry", entries)
	}
}

// A retrospective writes one lessons entry, however often it is recorded.
func TestRetroLessonIsOneEntry(t *testing.T) {
	e := newKnowledgeEnv(t)
	if _, err := e.enable(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	retro := dbid.NewV7()
	for range 2 {
		if err := e.svc.WriteRetroLesson(ctx, e.ws, retro, "dossier seat", []string{"three failures in a week"}); err != nil {
			t.Fatalf("write retro lesson: %v", err)
		}
	}
	var entries int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_link WHERE workspace_id = $1 AND idempotency_key = $2`,
		e.ws, "retro:"+util.UUIDToString(retro)).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Errorf("retro entries = %d, want 1", entries)
	}
}
