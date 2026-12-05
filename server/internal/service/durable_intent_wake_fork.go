package service

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/attribution"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// Trigger evidence kinds of a decision run: the agent resumes on a decision a person made
// about an intent or an app action. Such a run is not a workflow handoff.
const (
	TriggerEvidenceIntentDecision = "effect_intent"
	TriggerEvidenceAppDecision    = "app_action_request"
)

// EnqueueIntentDecisionRun wakes an agent with the decision on one of its intents
// (durable spec 5.3). It is EnqueueAppDecisionRun for intents: the same guards and
// the same run, with the intent as the trigger evidence.
func (s *TaskService) EnqueueIntentDecisionRun(ctx context.Context, issueID, agentID, actorID, intentID pgtype.UUID, note string) error {
	issue, err := s.Queries.GetIssue(ctx, issueID)
	if err != nil {
		return fmt.Errorf("load issue: %w", err)
	}
	agent, err := s.Queries.GetAgent(ctx, agentID)
	if err != nil {
		return fmt.Errorf("load agent: %w", err)
	}
	if agent.ArchivedAt.Valid {
		return ErrChatTaskAgentArchived
	}
	if !agent.RuntimeID.Valid {
		return ErrChatTaskAgentNoRuntime
	}
	if err := s.guardRunProjectAccess(ctx, issue, agent, actorID, actorID); err != nil {
		return err
	}
	if err := guardIssueNotInTriage(ctx, s.Queries, issue.ID, OriginDerived); err != nil {
		return err
	}
	overlay, err := s.buildRuntimeMCPOverlay(ctx, actorID, agent)
	if err != nil {
		return err
	}
	_, err = s.Queries.CreateWakeupTask(ctx, db.CreateWakeupTaskParams{
		ID:                   dbid.NewV7(),
		AgentID:              agent.ID,
		RuntimeID:            agent.RuntimeID,
		IssueID:              issue.ID,
		Priority:             priorityToInt(issue.Priority),
		TriggerSummary:       pgtype.Text{String: "Action intent decided", Valid: true},
		HandoffNote:          pgtype.Text{String: note, Valid: true},
		OriginatorUserID:     actorID,
		AccountableUserID:    actorID,
		OriginatorSource:     pgtype.Text{String: string(attribution.SourceDirectHuman), Valid: true},
		TriggerEvidenceKind:  pgtype.Text{String: TriggerEvidenceIntentDecision, Valid: true},
		TriggerEvidenceRefID: intentID,
		RuntimeMcpOverlay:    overlay.Overlay,
		RuntimeConnectedApps: overlay.ConnectedApps,
	})
	if err != nil {
		return fmt.Errorf("create intent decision run: %w", err)
	}
	return nil
}
