package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// Lessons (durable spec 9.2, as revised): when a settled outcome of an agent fails or is partly
// met, the lesson goes straight into the knowledge base, published at once. No issue is filed and
// no task waits to write it. One entry is written per agent and kind of failure, so a failure that
// repeats does not fill the base with copies; the entry is found later by the same retrieval that
// serves every issue run.

// LessonsKnowledgeKey is the base that holds what agents learned from work that did not pass.
const LessonsKnowledgeKey = "lessons"

// AgentLesson is one failed or partly met outcome, as the lesson records it.
type AgentLesson struct {
	WorkspaceID  pgtype.UUID
	AgentID      pgtype.UUID
	OutcomeID    pgtype.UUID
	IssueTitle   string
	WorkClass    string
	Verdict      string
	FailCause    string
	FailedChecks []string
	SettledAt    time.Time
}

// LessonRecorder writes lessons. OutcomeService calls it after a settled verdict commits.
type LessonRecorder interface {
	WriteAgentLesson(ctx context.Context, ws pgtype.UUID, lesson AgentLesson) error
}

// Pattern is the kind of failure a lesson is about: the kind of work, the verdict, the cause and the
// checks that were not met, sorted so the same failure gives the same pattern whatever the order.
func (l AgentLesson) Pattern() string {
	checks := slices.Clone(l.FailedChecks)
	slices.Sort(checks)
	return strings.Join([]string{l.WorkClass, l.Verdict, l.FailCause, strings.Join(checks, "\n")}, "\x1f")
}

// LessonIdempotencyKey is the key of an agent's lesson for one pattern.
func LessonIdempotencyKey(agentID pgtype.UUID, pattern string) string {
	return "lesson:" + util.UUIDToString(agentID) + ":" + patternHash(pattern)[:16]
}

// patternHash is the stored key of a pattern: the hex SHA-256 of the pattern text.
func patternHash(pattern string) string {
	sum := sha256.Sum256([]byte(pattern))
	return hex.EncodeToString(sum[:])
}

// Markdown renders the lesson the way it is stored and retrieved.
func (l AgentLesson) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Lesson: %s\n\n", l.IssueTitle)
	fmt.Fprintf(&b, "- Kind of work: %s\n", l.WorkClass)
	fmt.Fprintf(&b, "- Verdict: %s\n", l.Verdict)
	if l.FailCause != "" {
		fmt.Fprintf(&b, "- Cause: %s\n", l.FailCause)
	}
	fmt.Fprintf(&b, "- Date: %s\n", l.SettledAt.UTC().Format("2006-01-02"))
	b.WriteString("\n## Record\n\n")
	if len(l.FailedChecks) == 0 {
		b.WriteString("No acceptance check was met.\n")
	} else {
		b.WriteString("Checks not met:\n\n")
		for _, c := range l.FailedChecks {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}
	b.WriteString("\n## Applies to\n\n")
	fmt.Fprintf(&b, "Work of the kind %q. Before starting such work, check each listed item above is covered.\n", l.WorkClass)
	return b.String()
}

// WriteAgentLesson records a failed or partly met outcome. The lesson goes to the lessons base first,
// then the kind of failure is counted for the agent. The base write is idempotent, so a repeat returns
// the first entry and only the count moves.
func (s *KnowledgeService) WriteAgentLesson(ctx context.Context, ws pgtype.UUID, lesson AgentLesson) error {
	if s == nil {
		return nil
	}
	in := KnowledgeDocumentInput{
		KB:             LessonsKnowledgeKey,
		Title:          clipRunes("Lesson: "+lesson.IssueTitle, knowledgeMaxTitle),
		Content:        lesson.Markdown(),
		Publish:        true,
		SourceType:     "outcome",
		SourceID:       lesson.OutcomeID,
		IdempotencyKey: LessonIdempotencyKey(lesson.AgentID, lesson.Pattern()),
	}
	if err := s.writeLessonDoc(ctx, ws, in); err != nil {
		return err
	}
	_, err := s.Queries.UpsertAgentLessonOccurrence(ctx, db.UpsertAgentLessonOccurrenceParams{
		ID:           dbid.NewV7(),
		WorkspaceID:  ws,
		AgentID:      lesson.AgentID,
		PatternKey:   patternHash(lesson.Pattern()),
		WorkClass:    lesson.WorkClass,
		Verdict:      lesson.Verdict,
		FailCause:    lesson.FailCause,
		FailedChecks: lesson.FailedChecks,
		Title:        clipRunes(lesson.IssueTitle, 200),
		OutcomeID:    lesson.OutcomeID,
	})
	if err != nil {
		return fmt.Errorf("count agent lesson: %w", err)
	}
	return nil
}

// WriteRetroLesson publishes what a retrospective found to the lessons base at once. The entry is keyed
// by the retrospective's issue, so one retrospective writes one entry.
func (s *KnowledgeService) WriteRetroLesson(ctx context.Context, ws, retroIssue pgtype.UUID, name string, evidence []string) error {
	if s == nil {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Retrospective: %s\n\n", name)
	b.WriteString("What the retrospective found:\n\n")
	for _, line := range evidence {
		fmt.Fprintf(&b, "- %s\n", line)
	}
	return s.writeLessonDoc(ctx, ws, KnowledgeDocumentInput{
		KB:             LessonsKnowledgeKey,
		Title:          clipRunes("Retrospective: "+name, knowledgeMaxTitle),
		Content:        b.String(),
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

// writeLessonDoc publishes one lesson document. A workspace whose lessons base does not exist yet gets
// its default bases first, once.
func (s *KnowledgeService) writeLessonDoc(ctx context.Context, ws pgtype.UUID, in KnowledgeDocumentInput) error {
	err := s.writeSystem(ctx, ws, in)
	if errors.Is(err, ErrKnowledgeBaseNotFound) {
		if berr := s.backfillTaxonomy(ctx, ws); berr != nil {
			return fmt.Errorf("provision lessons base: %w", berr)
		}
		err = s.writeSystem(ctx, ws, in)
	}
	return err
}
