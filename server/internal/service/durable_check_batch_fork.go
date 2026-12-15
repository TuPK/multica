package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// With durable_batch_checks on, agent-judgment and command criteria are not started when a task
// reaches done. The hourly batch run starts them for the open outcomes instead, under three limits:
//   - never in a project with a local directory that may be edited in place: the verifier would
//     take the directory lock and queue behind that project's work;
//   - the workspace's daily token budget, durable_check_daily_token_cap in its settings. Zero, the
//     default, starts no checks; an outcome left unchecked settles on its step verdicts;
//   - batchTasksPerRun verification tasks per workspace in one run.
const batchTasksPerRun = 10

// batchWorkspace is what one run may still start in a workspace.
type batchWorkspace struct {
	open      bool
	tasksLeft int
}

// BatchChecks starts the agent checks of the open outcomes and returns how many verification tasks
// it enqueued. It does nothing while durable_batch_checks is off.
func (s *VerificationService) BatchChecks(ctx context.Context, now time.Time) (int, error) {
	if !s.outcomesEnabled(ctx) || !featureflags.DurableBatchChecksEnabled(ctx, s.Flags) {
		return 0, nil
	}
	workspaces := map[string]*batchWorkspace{}
	total := 0
	var after pgtype.Timestamptz
	var afterID pgtype.UUID
	for {
		page, err := s.Queries.ListSchedulableOutcomes(ctx, db.ListSchedulableOutcomesParams{
			AfterAt: after, AfterID: afterID, RowLimit: outcomeBatchSize,
		})
		if err != nil {
			return total, fmt.Errorf("list schedulable outcomes: %w", err)
		}
		for _, o := range page {
			n, err := s.batchOutcome(ctx, o, now, workspaces)
			if err != nil {
				slog.Error("durable checks: batch outcome failed", "outcome_id", util.UUIDToString(o.ID), "error", err)
				continue
			}
			total += n
		}
		if len(page) < outcomeBatchSize {
			return total, nil
		}
		last := page[len(page)-1]
		after, afterID = last.CreatedAt, last.ID
	}
}

// batchOutcome starts the agent criteria of one outcome that no check has handled yet, when the
// project, the workspace budget and the run's task limit allow it.
func (s *VerificationService) batchOutcome(ctx context.Context, o db.WorkOutcome, now time.Time, workspaces map[string]*batchWorkspace) (int, error) {
	criteria, err := s.Queries.ListIssueAcceptanceCriteria(ctx, db.ListIssueAcceptanceCriteriaParams{WorkspaceID: o.WorkspaceID, IssueID: o.IssueID})
	if err != nil {
		return 0, fmt.Errorf("list criteria: %w", err)
	}
	var candidates []db.AcceptanceCriterion
	for _, c := range criteria {
		if c.ArchivedAt.Valid || (c.CheckKind != CheckKindAgentJudgment && c.CheckKind != CheckKindCommand) {
			continue
		}
		candidates = append(candidates, c)
	}
	if len(candidates) == 0 {
		return 0, nil
	}
	handled, err := s.handledCriteria(ctx, o)
	if err != nil {
		return 0, err
	}
	openPanels, err := s.openJuryCriteria(ctx, o)
	if err != nil {
		return 0, err
	}
	var open []db.AcceptanceCriterion
	for _, c := range candidates {
		id := util.UUIDToString(c.ID)
		if handled[id] || openPanels[id] {
			continue
		}
		open = append(open, c)
	}
	if len(open) == 0 {
		return 0, nil
	}

	ws := s.batchWorkspaceState(ctx, o.WorkspaceID, now, workspaces)
	if !ws.open || ws.tasksLeft == 0 {
		return 0, nil
	}
	issue, err := s.Queries.GetIssue(ctx, o.IssueID)
	if err != nil {
		return 0, fmt.Errorf("load issue: %w", err)
	}
	if issue.ProjectID.Valid {
		inPlace, err := s.Queries.CountInPlaceDirectoriesOfProject(ctx, issue.ProjectID)
		if err != nil {
			return 0, fmt.Errorf("count in-place directories: %w", err)
		}
		if inPlace > 0 {
			return 0, nil
		}
	}

	var agentChecks []db.AcceptanceCriterion
	for _, c := range open {
		if s.Jury != nil {
			eligible, err := s.Jury.Eligible(ctx, o, c)
			if err != nil {
				return 0, err
			}
			if eligible {
				if err := s.Jury.Open(ctx, o, c); err != nil {
					return 0, err
				}
				continue
			}
		}
		agentChecks = append(agentChecks, c)
	}
	if len(agentChecks) == 0 {
		return 0, nil
	}
	ws.tasksLeft--
	if err := s.assignAgentChecks(ctx, o, agentChecks); err != nil {
		return 0, err
	}
	return 1, nil
}

// openJuryCriteria returns the criteria of o whose jury panel is open; the per-minute job owns them.
func (s *VerificationService) openJuryCriteria(ctx context.Context, o db.WorkOutcome) (map[string]bool, error) {
	open := map[string]bool{}
	if s.Jury == nil {
		return open, nil
	}
	panels, err := s.Queries.ListJuryPanelsForOutcome(ctx, db.ListJuryPanelsForOutcomeParams{WorkspaceID: o.WorkspaceID, OutcomeID: o.ID})
	if err != nil {
		return nil, fmt.Errorf("list jury panels: %w", err)
	}
	for _, p := range panels {
		if p.State == juryStateOpen {
			open[util.UUIDToString(p.CriterionID)] = true
		}
	}
	return open, nil
}

// batchWorkspaceState reads a workspace's budget once per run. A budget it cannot read is closed,
// so an unreadable budget starts nothing.
func (s *VerificationService) batchWorkspaceState(ctx context.Context, ws pgtype.UUID, now time.Time, states map[string]*batchWorkspace) *batchWorkspace {
	key := util.UUIDToString(ws)
	if st, ok := states[key]; ok {
		return st
	}
	st := &batchWorkspace{tasksLeft: batchTasksPerRun}
	settings, _ := s.verifierSettings(ctx, ws)
	if limit := settings.DurableCheckDailyTokenCap; limit > 0 {
		spent, err := s.Queries.SumVerificationTokensSince(ctx, db.SumVerificationTokensSinceParams{
			WorkspaceID: ws, Since: pgtype.Timestamptz{Time: now.Add(-24 * time.Hour), Valid: true},
		})
		if err != nil {
			slog.Warn("durable checks: read token budget failed", "workspace_id", key, "error", err)
		} else {
			st.open = spent < limit
		}
	}
	states[key] = st
	return st
}
