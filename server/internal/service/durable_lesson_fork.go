package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// Lessons (durable spec 9.2, as revised). When a settled outcome of an agent fails or is partly met,
// the lesson is recorded in the same transaction that settles it: a row counts the kind of failure for
// the agent, and the row keeps what a reader needs. A background pass then publishes the lesson to the
// lessons base, so no request waits on the knowledge sidecar and no issue waits on a lesson. One base
// entry is made per kind of failure, whichever agent hit it, so the squad shares one entry.

// LessonsKnowledgeKey is the base that holds what agents learned from work that did not pass.
const LessonsKnowledgeKey = "lessons"

// LessonKindKey is the knowledge kind of a lesson entry: its headings say what to do instead first,
// because a run reads only the opening of a passage.
const LessonKindKey = "agent_lesson"

// lessonSituationRunes caps the issue description kept in a lesson.
const lessonSituationRunes = 600

// AgentLesson is one failed or partly met outcome, as the lesson records it.
type AgentLesson struct {
	WorkspaceID  pgtype.UUID
	AgentID      pgtype.UUID
	AgentName    string
	OutcomeID    pgtype.UUID
	IssueTitle   string
	Situation    string
	WorkClass    string
	Verdict      string
	FailCause    string
	FailedChecks []string
	Misses       []LessonMiss
	SettledAt    time.Time
	// Occurrences is how many times this kind of failure has happened for the agent.
	Occurrences int32
}

// LessonMiss is one acceptance criterion that was not met, with the verifier's note on why.
type LessonMiss struct {
	Criterion string
	Note      string
}

// Pattern is the kind of failure a lesson is about: the kind of work, the verdict, the cause and the
// checks that were not met, sorted so the same failure gives the same pattern whatever the order.
func (l AgentLesson) Pattern() string {
	checks := slices.Clone(l.FailedChecks)
	slices.Sort(checks)
	return strings.Join([]string{l.WorkClass, l.Verdict, l.FailCause, strings.Join(checks, "\n")}, "\x1f")
}

// PatternKey is the stored key of a pattern: the hex SHA-256 of the pattern text.
func (l AgentLesson) PatternKey() string {
	return patternHash(l.Pattern())
}

func patternHash(pattern string) string {
	sum := sha256.Sum256([]byte(pattern))
	return hex.EncodeToString(sum[:])
}

// LessonIdempotencyKey is the base entry's key for a kind of failure. It is shared by the squad, so it
// holds no agent.
func LessonIdempotencyKey(patternKey string) string {
	return "lesson:" + patternKey[:16]
}

// lessonWriteKey is the key of the nth base entry written for a kind of failure. The first keeps the
// unsuffixed key, so an entry written before versions existed is the first one; a recurrence is written
// under the next number and supersedes the one before.
func lessonWriteKey(patternKey string, n int32) string {
	if n <= 1 {
		return LessonIdempotencyKey(patternKey)
	}
	return LessonIdempotencyKey(patternKey) + ":" + strconv.Itoa(int(n))
}

// Markdown renders the lesson. The first section is what to do instead, because a run reads the
// first few hundred characters of a passage.
func (l AgentLesson) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Lesson: %s\n\n", l.IssueTitle)
	b.WriteString("## What to do instead\n\n")
	if len(l.Misses) == 0 && len(l.FailedChecks) == 0 {
		b.WriteString("- Check every acceptance criterion of the issue before reporting it done.\n")
	}
	for _, m := range l.Misses {
		fmt.Fprintf(&b, "- Before reporting done, meet: %s\n", m.Criterion)
		if m.Note != "" {
			fmt.Fprintf(&b, "  Verifier said: %s\n", m.Note)
		}
	}
	for _, c := range l.FailedChecks {
		if !lessonHasMiss(l.Misses, c) {
			fmt.Fprintf(&b, "- Before reporting done, meet: %s\n", c)
		}
	}
	b.WriteString("\n## Situation\n\n")
	fmt.Fprintf(&b, "- Issue: %s\n", l.IssueTitle)
	fmt.Fprintf(&b, "- Kind of work: %s\n", l.WorkClass)
	if l.AgentName != "" {
		fmt.Fprintf(&b, "- Done by: %s\n", l.AgentName)
	}
	fmt.Fprintf(&b, "- Settled: %s\n", l.SettledAt.UTC().Format("2006-01-02"))
	if l.Occurrences > 1 {
		fmt.Fprintf(&b, "- Times seen: %d\n", l.Occurrences)
	}
	if l.Situation != "" {
		fmt.Fprintf(&b, "\n%s\n", l.Situation)
	}
	b.WriteString("\n## What failed\n\n")
	fmt.Fprintf(&b, "- Verdict: %s\n", l.Verdict)
	if l.FailCause != "" {
		fmt.Fprintf(&b, "- Cause: %s\n", l.FailCause)
	}
	b.WriteString("\n## Applies to\n\n")
	fmt.Fprintf(&b, "Work of the kind %q. Read this before starting such work.\n", l.WorkClass)
	return b.String()
}

func lessonHasMiss(misses []LessonMiss, criterion string) bool {
	for _, m := range misses {
		if m.Criterion == criterion {
			return true
		}
	}
	return false
}

// recordAgentLesson counts a failure of an agent inside the transaction that settles it. It writes no
// knowledge: the publish pass does that later, so settling never waits on the sidecar.
func recordAgentLesson(ctx context.Context, q *db.Queries, lesson AgentLesson) error {
	checks := lesson.FailedChecks
	if checks == nil {
		checks = []string{}
	}
	misses := make([]string, 0, len(lesson.Misses))
	for _, m := range lesson.Misses {
		line := "- " + m.Criterion
		if m.Note != "" {
			line += " (verifier: " + m.Note + ")"
		}
		misses = append(misses, line)
	}
	_, err := q.UpsertAgentLessonOccurrence(ctx, db.UpsertAgentLessonOccurrenceParams{
		ID:           dbid.NewV7(),
		WorkspaceID:  lesson.WorkspaceID,
		AgentID:      lesson.AgentID,
		AgentName:    clipRunes(lesson.AgentName, 200),
		PatternKey:   lesson.PatternKey(),
		WorkClass:    lesson.WorkClass,
		Verdict:      lesson.Verdict,
		FailCause:    lesson.FailCause,
		FailedChecks: checks,
		Title:        clipRunes(lesson.IssueTitle, 200),
		Situation:    clipRunes(lesson.Situation, 2000),
		Misses:       clipRunes(strings.Join(misses, "\n"), 8000),
		OutcomeID:    lesson.OutcomeID,
	})
	if err != nil {
		return fmt.Errorf("count agent lesson: %w", err)
	}
	return nil
}

// PublishPendingLessons writes each lesson that has no base entry yet, or whose failure recurred since
// its entry was written, oldest first, and marks it published. A recurrence is written as the next
// version of the entry and supersedes the one before, so the base holds one live entry per kind of
// failure. A failed write is logged and left for the next pass. It returns how many it published.
func (s *KnowledgeService) PublishPendingLessons(ctx context.Context, limit int32) (int, error) {
	if s == nil {
		return 0, nil
	}
	rows, err := s.Queries.ListAgentLessonsToPublish(ctx, limit)
	if err != nil {
		return 0, fmt.Errorf("list lessons to publish: %w", err)
	}
	published := 0
	for _, r := range rows {
		lesson := AgentLesson{
			WorkspaceID:  r.WorkspaceID,
			AgentID:      r.AgentID,
			AgentName:    r.AgentName,
			OutcomeID:    r.LastOutcomeID,
			IssueTitle:   r.Title,
			Situation:    r.Situation,
			WorkClass:    r.WorkClass,
			Verdict:      r.Verdict,
			FailCause:    r.FailCause,
			FailedChecks: r.FailedChecks,
			Misses:       parseLessonMisses(r.Misses),
			SettledAt:    r.FirstSeenAt.Time,
			Occurrences:  r.Occurrences,
		}
		writes := r.PublishedWrites + 1
		in := KnowledgeDocumentInput{
			KB:             LessonsKnowledgeKey,
			Kind:           LessonKindKey,
			Title:          clipRunes("Lesson ("+r.WorkClass+"): "+r.Title, knowledgeMaxTitle),
			Content:        lesson.Markdown(),
			Publish:        true,
			SourceType:     "outcome",
			SourceID:       r.LastOutcomeID,
			IdempotencyKey: lessonWriteKey(r.PatternKey, writes),
		}
		if writes > 1 {
			prev, err := s.Queries.GetKnowledgeLinkByKey(ctx, db.GetKnowledgeLinkByKeyParams{
				WorkspaceID: r.WorkspaceID, IdempotencyKey: lessonWriteKey(r.PatternKey, writes-1),
			})
			switch {
			case err == nil:
				in.SupersedesLinkID = prev.ID
			case errors.Is(err, pgx.ErrNoRows):
				// The entry it replaces is gone: publish the new one without superseding anything.
			default:
				slog.Warn("lesson: previous entry not loaded, retried next pass", "lesson_id", util.UUIDToString(r.ID), "error", err)
				continue
			}
		}
		if err := s.writeLessonDoc(ctx, r.WorkspaceID, in); err != nil {
			slog.Warn("lesson: publish failed, retried next pass", "lesson_id", util.UUIDToString(r.ID), "error", err)
			continue
		}
		if err := s.Queries.MarkAgentLessonPublished(ctx, db.MarkAgentLessonPublishedParams{
			WorkspaceID: r.WorkspaceID, ID: r.ID, SeenAt: r.LastSeenAt,
		}); err != nil {
			return published, fmt.Errorf("mark lesson published: %w", err)
		}
		published++
	}
	return published, nil
}

// BugFixLesson is what the developer of a fixed bug records once the fix is verified: the root cause
// and what to do instead. It is one entry per issue, written at once, not counted with the failures of
// the verifier.
type BugFixLesson struct {
	IssueID         pgtype.UUID
	IssueTitle      string
	AgentName       string
	RootCause       string
	WhatToDoInstead string
}

// bugFixKeyPrefix keys the bug-fix entries by issue, so a retry of the record returns the first write.
const bugFixKeyPrefix = "bugfix:"

// Markdown renders the bug-fix lesson with the same sections as a failure lesson, what to do instead
// first.
func (l BugFixLesson) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Lesson: %s\n\n", l.IssueTitle)
	b.WriteString("## What to do instead\n\n")
	fmt.Fprintf(&b, "- %s\n", lessonLine(l.WhatToDoInstead))
	b.WriteString("\n## Situation\n\n")
	fmt.Fprintf(&b, "- Issue: %s\n", l.IssueTitle)
	b.WriteString("- Kind of work: bug fix\n")
	if l.AgentName != "" {
		fmt.Fprintf(&b, "- Done by: %s\n", l.AgentName)
	}
	b.WriteString("\n## What failed\n\n")
	fmt.Fprintf(&b, "- Root cause: %s\n", lessonLine(l.RootCause))
	b.WriteString("\n## Applies to\n\n")
	b.WriteString("Work that touches the code or behaviour this bug was in. Read this before changing it.\n")
	return b.String()
}

// lessonLine collapses a value to one line, so a multi-line answer cannot break the markdown structure.
func lessonLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// RecordBugFixLesson writes the bug-fix lesson to the lessons base, keyed by its issue.
func (s *KnowledgeService) RecordBugFixLesson(ctx context.Context, ws pgtype.UUID, in BugFixLesson) error {
	if s == nil {
		return nil
	}
	return s.writeLessonDoc(ctx, ws, KnowledgeDocumentInput{
		KB:             LessonsKnowledgeKey,
		Kind:           LessonKindKey,
		Title:          clipRunes("Lesson (bug fix): "+in.IssueTitle, knowledgeMaxTitle),
		Content:        in.Markdown(),
		Publish:        true,
		SourceType:     "issue",
		SourceID:       in.IssueID,
		IdempotencyKey: bugFixKeyPrefix + util.UUIDToString(in.IssueID),
	})
}

// parseLessonMisses reads the stored misses back: one line per criterion, with the verifier's note in
// brackets. A criterion's text never holds the note marker, so the split is exact.
func parseLessonMisses(stored string) []LessonMiss {
	var out []LessonMiss
	for _, line := range strings.Split(stored, "\n") {
		line = strings.TrimPrefix(line, "- ")
		if line == "" {
			continue
		}
		m := LessonMiss{Criterion: line}
		if i := strings.LastIndex(line, " (verifier: "); i >= 0 && strings.HasSuffix(line, ")") {
			m = LessonMiss{Criterion: line[:i], Note: strings.TrimSuffix(line[i+len(" (verifier: "):], ")")}
		}
		out = append(out, m)
	}
	return out
}

// WriteRetroLesson publishes what a retrospective found to the lessons base at once. The entry is keyed
// by the retrospective's issue, so one retrospective writes one entry.
func (s *KnowledgeService) WriteRetroLesson(ctx context.Context, ws, retroIssue pgtype.UUID, name string, evidence []string) error {
	if s == nil {
		return nil
	}
	var what strings.Builder
	for _, line := range evidence {
		fmt.Fprintf(&what, "- %s\n", line)
	}
	content := fmt.Sprintf("# Lesson: retrospective of %s\n\n", name) +
		"## What to do instead\n\n" +
		"- Follow the actions the retrospective issue for " + name + " agreed on.\n\n" +
		"## Situation\n\n" +
		"- Retrospective: " + name + "\n\n" +
		"## What failed\n\n" + what.String() + "\n" +
		"## Applies to\n\n" +
		"Work of the kind the retrospective names.\n"
	return s.writeLessonDoc(ctx, ws, KnowledgeDocumentInput{
		KB:             LessonsKnowledgeKey,
		Kind:           LessonKindKey,
		Title:          clipRunes("Lesson (retrospective): "+name, knowledgeMaxTitle),
		Content:        content,
		Publish:        true,
		SourceType:     "retro",
		SourceID:       retroIssue,
		IdempotencyKey: "retro:" + util.UUIDToString(retroIssue),
	})
}

// recordRetroLesson writes a retrospective's record to the lessons base. A failure is logged, so the
// retrospective issue stands.
func (s *RetroService) recordRetroLesson(ctx context.Context, ws, retroIssue pgtype.UUID, c RetroCandidate) {
	if s.Knowledge == nil {
		return
	}
	if err := s.Knowledge.WriteRetroLesson(ctx, ws, retroIssue, c.Name, c.Evidence); err != nil {
		slog.Warn("retro: lesson not recorded", "workspace_id", util.UUIDToString(ws), "error", err)
	}
}

// writeLessonDoc publishes one lesson document. A workspace whose lessons base or kind does not exist
// yet is provisioned once, then the write is retried.
func (s *KnowledgeService) writeLessonDoc(ctx context.Context, ws pgtype.UUID, in KnowledgeDocumentInput) error {
	err := s.writeSystem(ctx, ws, in)
	if errors.Is(err, ErrKnowledgeBaseNotFound) || errors.Is(err, ErrKnowledgeKindNotFound) {
		if berr := s.backfillTaxonomy(ctx, ws); berr != nil {
			return fmt.Errorf("provision lessons base: %w", berr)
		}
		err = s.writeSystem(ctx, ws, in)
	}
	return err
}
