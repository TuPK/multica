package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// TestAgentLessonRepeatsCountOnce: the same failure twice keeps one lesson entry and counts two
// occurrences; a different failure of the same agent is a second kind with its own count.
func TestAgentLessonRepeatsCountOnce(t *testing.T) {
	e := newKnowledgeEnv(t)
	if _, err := e.enable(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	agent := util.MustParseUUID(e.liveAgent)
	lesson := func(checks ...string) AgentLesson {
		return AgentLesson{
			WorkspaceID:  e.ws,
			AgentID:      agent,
			OutcomeID:    dbid.NewV7(),
			IssueTitle:   "Write the spec",
			WorkClass:    "general",
			Verdict:      "fail",
			FailCause:    "criteria",
			FailedChecks: checks,
			SettledAt:    time.Now(),
		}
	}
	first := lesson("tests pass")
	for range 2 {
		if err := e.svc.WriteAgentLesson(ctx, e.ws, lesson("tests pass")); err != nil {
			t.Fatalf("write lesson: %v", err)
		}
	}
	if err := e.svc.WriteAgentLesson(ctx, e.ws, lesson("tests pass", "docs updated")); err != nil {
		t.Fatalf("write second kind: %v", err)
	}

	rows, err := e.q.ListAgentLessons(ctx, db.ListAgentLessonsParams{WorkspaceID: e.ws, AgentID: agent, RowLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("kinds = %d, want 2", len(rows))
	}
	if rows[0].Occurrences != 2 || rows[1].Occurrences != 1 {
		t.Errorf("occurrences = %d and %d, want 2 and 1", rows[0].Occurrences, rows[1].Occurrences)
	}

	var entries int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_link WHERE workspace_id = $1 AND idempotency_key = $2`,
		e.ws, LessonIdempotencyKey(agent, first.Pattern())).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Errorf("knowledge entries for the repeated failure = %d, want 1", entries)
	}
}

// TestRetroLessonIsOneEntry: a retrospective writes one lessons entry, however often it is recorded.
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
