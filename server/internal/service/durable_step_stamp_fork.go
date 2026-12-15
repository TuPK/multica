package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// stampSteps derives the verdict of each work step of the outcome's issue and stores it. With batch
// checks on, each step that failed also gets a lesson for its own agent. It runs in a savepoint, so a
// failure leaves the outcome's verdict as it was.
func (s *OutcomeService) stampSteps(ctx context.Context, tx pgx.Tx, o db.WorkOutcome) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		slog.Warn("step verdicts: savepoint", "outcome_id", util.UUIDToString(o.ID), "error", err)
		return
	}
	lessons := featureflags.DurableBatchChecksEnabled(ctx, s.Flags)
	if err := stampStepVerdicts(ctx, db.New(sp), o, s.now(), lessons); err != nil {
		if rerr := sp.Rollback(ctx); rerr != nil {
			slog.Warn("step verdicts: rollback", "outcome_id", util.UUIDToString(o.ID), "error", rerr)
		}
		slog.Warn("step verdicts: not stored, verdict stands", "outcome_id", util.UUIDToString(o.ID), "error", err)
		return
	}
	if err := sp.Commit(ctx); err != nil {
		slog.Warn("step verdicts: commit savepoint", "outcome_id", util.UUIDToString(o.ID), "error", err)
	}
}

// stampStepVerdicts reads the steps and the status history of the outcome's issue, derives the
// verdicts, and writes every non-empty one. A fail becomes a lesson when lessons is true.
func stampStepVerdicts(ctx context.Context, q *db.Queries, o db.WorkOutcome, now time.Time, lessons bool) error {
	steps, err := q.ListStepFactsForIssue(ctx, db.ListStepFactsForIssueParams{WorkspaceID: o.WorkspaceID, IssueID: o.IssueID})
	if err != nil {
		return fmt.Errorf("list steps: %w", err)
	}
	history, err := q.ListIssueStatusHistory(ctx, db.ListIssueStatusHistoryParams{WorkspaceID: o.WorkspaceID, IssueID: o.IssueID})
	if err != nil {
		return fmt.Errorf("list status history: %w", err)
	}
	in := StepVerdictInput{}
	byTask := make(map[string]db.ListStepFactsForIssueRow, len(steps))
	for _, r := range steps {
		id := util.UUIDToString(r.TaskID)
		byTask[id] = r
		in.Steps = append(in.Steps, StepFact{
			TaskID: id, Stage: r.Stage, Kind: r.Kind, CompletedAt: r.CompletedAt.Time,
			Gate: r.GateResult, GateCodes: r.GateCodes,
		})
	}
	for _, h := range history {
		in.Transitions = append(in.Transitions, TransitionFact{From: h.FromStatusKey, To: h.ToStatusKey, At: h.CreatedAt.Time})
	}
	var issue db.Issue
	for _, v := range DeriveStepVerdicts(in) {
		if v.Verdict == "none" {
			continue
		}
		taskID, err := util.ParseUUID(v.TaskID)
		if err != nil {
			return fmt.Errorf("step task id: %w", err)
		}
		codes := v.Codes
		if codes == nil {
			codes = []string{}
		}
		if _, err := q.UpdateWorkStepVerdict(ctx, db.UpdateWorkStepVerdictParams{
			WorkspaceID: o.WorkspaceID, TaskID: taskID, Verdict: v.Verdict, ReasonCodes: codes,
		}); err != nil {
			return fmt.Errorf("store step verdict: %w", err)
		}
		if !lessons || v.Verdict != stepFail {
			continue
		}
		if issue.ID == (pgtype.UUID{}) {
			issue, err = q.GetIssue(ctx, o.IssueID)
			if err != nil {
				return fmt.Errorf("load issue for lesson: %w", err)
			}
		}
		if err := recordStepLesson(ctx, q, o, issue, byTask[v.TaskID], codes, now); err != nil {
			return err
		}
	}
	return nil
}

// recordStepLesson writes the lesson of a failed step to the agent that did the step. The kind of
// failure is the step's stage with its reason codes, so the same mistake by the same agent counts up
// one entry.
func recordStepLesson(ctx context.Context, q *db.Queries, o db.WorkOutcome, issue db.Issue, step db.ListStepFactsForIssueRow, codes []string, now time.Time) error {
	name := ""
	if agent, err := q.GetAgent(ctx, step.AgentID); err == nil {
		name = agent.Name
	}
	stage := step.Stage
	if stage == "" {
		stage = "other"
	}
	if len(codes) == 0 {
		codes = []string{"criteria_unmet"}
	}
	return recordAgentLesson(ctx, q, AgentLesson{
		WorkspaceID:  o.WorkspaceID,
		AgentID:      step.AgentID,
		AgentName:    name,
		OutcomeID:    o.ID,
		IssueTitle:   issue.Title,
		Situation:    clipRunes(issue.Description.String, lessonSituationRunes),
		WorkClass:    "step:" + stage,
		Verdict:      stepFail,
		FailCause:    "criteria",
		FailedChecks: codes,
		SettledAt:    now,
	})
}
