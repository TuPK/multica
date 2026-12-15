package service

import (
	"context"
	"fmt"
	"regexp"
	"sync"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/jackc/pgx/v5/pgtype"
)

// StepService writes one work_step row per completed agent task. It runs no agent: it reads
// completed tasks and their token usage, then writes rows. A task that already has a row is
// skipped by its unique task id, so a re-read after a restart writes nothing.
type StepService struct {
	Queries *db.Queries

	mu      sync.Mutex
	after   pgtype.Timestamptz
	afterID pgtype.UUID
}

const (
	stepIngestPageSize = 200
	stepIngestMaxPages = 10
)

// Ingest records the steps of completed tasks after the in-memory cursor, up to
// stepIngestMaxPages pages per run. It returns how many new rows it wrote. A fresh process
// starts from the beginning of time: the first run backfills history, later runs are short.
func (s *StepService) Ingest(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	written, after, afterID, err := s.ingestPages(ctx, s.after, s.afterID, stepIngestMaxPages)
	s.after, s.afterID = after, afterID
	return written, err
}

// ingestPages walks keyset pages from the given cursor. On error it returns the cursor of the
// last task it recorded, so the next run resumes there without skipping a task.
func (s *StepService) ingestPages(ctx context.Context, after pgtype.Timestamptz, afterID pgtype.UUID, maxPages int) (int, pgtype.Timestamptz, pgtype.UUID, error) {
	written := 0
	for page := 0; page < maxPages; page++ {
		rows, err := s.Queries.ListCompletedTasksForSteps(ctx, db.ListCompletedTasksForStepsParams{
			AfterAt: after, AfterID: afterID, RowLimit: stepIngestPageSize,
		})
		if err != nil {
			return written, after, afterID, fmt.Errorf("list completed tasks: %w", err)
		}
		for _, r := range rows {
			n, err := s.recordStep(ctx, r)
			if err != nil {
				return written, after, afterID, err
			}
			written += int(n)
			after, afterID = r.CompletedAt, r.TaskID
		}
		if len(rows) < stepIngestPageSize {
			break
		}
	}
	return written, after, afterID, nil
}

func (s *StepService) recordStep(ctx context.Context, r db.ListCompletedTasksForStepsRow) (int64, error) {
	usage, err := s.Queries.SumTaskUsageTokens(ctx, r.TaskID)
	if err != nil {
		return 0, fmt.Errorf("sum task usage: %w", err)
	}
	kind := "work"
	if r.DurableKind == "verification" {
		kind = "verification"
	}
	n, err := s.Queries.InsertWorkStepIfAbsent(ctx, db.InsertWorkStepIfAbsentParams{
		ID:          dbid.NewV7(),
		WorkspaceID: r.WorkspaceID,
		IssueID:     r.IssueID,
		TaskID:      r.TaskID,
		AgentID:     r.AgentID,
		SquadID:     r.SquadID,
		ProjectID:   r.ProjectID,
		Stage:       stageOfAgent(r.AgentName),
		Kind:        kind,
		TokensIn:    usage.TokensIn,
		TokensOut:   usage.TokensOut,
		CompletedAt: r.CompletedAt,
	})
	if err != nil {
		return 0, fmt.Errorf("insert work step: %w", err)
	}
	return n, nil
}

// sdlcStageByRoleName maps the names of the SDLC squad templates to their role keys. A squad
// member row stores only leader, reviewer or member, so the stage comes from the agent name.
// Agents outside these names get an empty stage.
var sdlcStageByRoleName = map[string]string{
	"SDLC Lead":              "lead",
	"SDLC Product Analyst":   "analyst",
	"SDLC UX Designer":       "ux",
	"SDLC Architect":         "architect",
	"SDLC Developer":         "developer",
	"SDLC Bug Fixer":         "fixer",
	"SDLC Code Reviewer":     "reviewer",
	"SDLC QA Tester":         "qa",
	"SDLC Security Reviewer": "security",
	"SDLC DevOps":            "devops",
}

// squadCopySuffix strips the copy suffix squads add to the agent names they share, for example
// "SDLC QA Tester (SDLC_2)".
var squadCopySuffix = regexp.MustCompile(` \(SDLC_\d+\)$`)

func stageOfAgent(agentName string) string {
	return sdlcStageByRoleName[squadCopySuffix.ReplaceAllString(agentName, "")]
}
