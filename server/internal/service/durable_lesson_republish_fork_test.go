package service

import (
	"context"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/util"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// A failure that recurs after its entry was written is written again as the next version, and the
// version before it is superseded. Nothing is written while the failure stays the same.
func TestRecurringLessonIsWrittenAgainAndSupersedesTheOld(t *testing.T) {
	e := newKnowledgeEnv(t)
	if _, err := e.enable(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := lessonOf(e, "tests pass")
	if err := recordAgentLesson(ctx, e.q, first); err != nil {
		t.Fatal(err)
	}
	publish := func() {
		// The pass covers every workspace of the shared test database, so only this pattern is checked.
		if _, err := e.svc.PublishPendingLessons(ctx, 10000); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	publish()
	if err := recordAgentLesson(ctx, e.q, lessonOf(e, "tests pass")); err != nil {
		t.Fatal(err)
	}
	publish()
	var writes int
	if err := e.pool.QueryRow(ctx, `SELECT published_writes FROM agent_lesson WHERE workspace_id = $1 AND pattern_key = $2`,
		e.ws, first.PatternKey()).Scan(&writes); err != nil {
		t.Fatal(err)
	}
	if writes != 2 {
		t.Fatalf("published_writes after a recurrence = %d, want 2", writes)
	}
	publish()
	if err := e.pool.QueryRow(ctx, `SELECT published_writes FROM agent_lesson WHERE workspace_id = $1 AND pattern_key = $2`,
		e.ws, first.PatternKey()).Scan(&writes); err != nil {
		t.Fatal(err)
	}
	if writes != 2 {
		t.Fatalf("published_writes with no new failure = %d, want still 2", writes)
	}

	key := LessonIdempotencyKey(first.PatternKey())
	var firstID, secondID, supersedes string
	if err := e.pool.QueryRow(ctx, `SELECT id::text FROM knowledge_link WHERE workspace_id = $1 AND idempotency_key = $2`,
		e.ws, key).Scan(&firstID); err != nil {
		t.Fatalf("first version: %v", err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT id::text, COALESCE(supersedes_link_id::text, '') FROM knowledge_link
		WHERE workspace_id = $1 AND idempotency_key = $2`, e.ws, key+":2").Scan(&secondID, &supersedes); err != nil {
		t.Fatalf("second version: %v", err)
	}
	if supersedes != firstID {
		t.Errorf("second version supersedes %q, want the first version %q", supersedes, firstID)
	}

	var pending int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM agent_lesson WHERE workspace_id = $1 AND (published_at IS NULL OR last_seen_at > published_at)`,
		e.ws).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if writes != 2 || pending != 0 {
		t.Errorf("published_writes = %d, lessons still to publish = %d; want 2 and 0", writes, pending)
	}
}

// A bug fixed by an agent is one entry per issue: a retry of the record writes nothing new, and the
// entry is not merged with the verifier's failures.
func TestBugFixLessonIsOneEntryPerIssue(t *testing.T) {
	e := newKnowledgeEnv(t)
	if _, err := e.enable(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	issue := dbid.NewV7()
	in := BugFixLesson{
		IssueID:         issue,
		IssueTitle:      "[Bug] randomUUID is missing over plain HTTP",
		AgentName:       "doer",
		RootCause:       "crypto.randomUUID exists only in secure contexts",
		WhatToDoInstead: "Use a UUID helper when crypto.randomUUID is undefined",
	}
	for range 2 {
		if err := e.svc.RecordBugFixLesson(ctx, e.ws, in); err != nil {
			t.Fatalf("record bug-fix lesson: %v", err)
		}
	}
	var entries int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_link WHERE workspace_id = $1 AND idempotency_key = $2`,
		e.ws, "bugfix:"+util.UUIDToString(issue)).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Errorf("entries for the issue = %d, want 1", entries)
	}
}

func TestLessonWriteKeysVersionTheEntry(t *testing.T) {
	const pattern = "0123456789abcdef0123456789abcdef"
	base := LessonIdempotencyKey(pattern)
	if got := lessonWriteKey(pattern, 0); got != base {
		t.Errorf("version 0 key = %q, want the unsuffixed %q", got, base)
	}
	if got := lessonWriteKey(pattern, 1); got != base {
		t.Errorf("version 1 key = %q, want the unsuffixed %q", got, base)
	}
	if got := lessonWriteKey(pattern, 2); got != base+":2" {
		t.Errorf("version 2 key = %q, want %q", got, base+":2")
	}
}

func TestBugFixLessonMarkdownLeadsWithWhatToDoInstead(t *testing.T) {
	md := BugFixLesson{
		IssueTitle:      "[Bug] crash on save",
		AgentName:       "doer",
		RootCause:       "the form\nsent an empty id",
		WhatToDoInstead: "Validate the id\nbefore the request",
	}.Markdown()
	instead := strings.Index(md, "## What to do instead")
	situation := strings.Index(md, "## Situation")
	if instead < 0 || situation < 0 || instead > situation {
		t.Fatalf("sections out of order:\n%s", md)
	}
	if !strings.Contains(md, "- Root cause: the form sent an empty id\n") {
		t.Errorf("root cause not on one line:\n%s", md)
	}
	if !strings.Contains(md, "- Validate the id before the request\n") {
		t.Errorf("advice not on one line:\n%s", md)
	}
}
