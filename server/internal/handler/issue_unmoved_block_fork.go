package handler

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/protocol"
)

// unmovedReruns counts the agent's newest runs on the issue that were all re-runs for
// not moving it. Any other run in between starts the count again.
func (h *Handler) unmovedReruns(ctx context.Context, issueID, agentID pgtype.UUID) (int, error) {
	tasks, err := h.Queries.ListTasksByIssue(ctx, issueID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range tasks {
		if t.AgentID != agentID {
			continue
		}
		if t.HandoffNote.String != unmovedRunBrief {
			break
		}
		n++
	}
	return n, nil
}

// blockUnmovedIssue moves an issue that re-runs cannot advance to blocked, hands it to
// that step's handler and writes the report the handler reads. A workflow without a
// blocked step keeps the status.
func (h *Handler) blockUnmovedIssue(ctx context.Context, prev db.Issue, agentID pgtype.UUID) error {
	params := db.UpdateIssueParams{
		ID:            prev.ID,
		Status:        pgtype.Text{String: issuestatus.Blocked, Valid: true},
		AssigneeType:  prev.AssigneeType,
		AssigneeID:    prev.AssigneeID,
		StartDate:     prev.StartDate,
		DueDate:       prev.DueDate,
		ParentIssueID: prev.ParentIssueID,
		ProjectID:     prev.ProjectID,
		Stage:         prev.Stage,
	}
	handoff, err := h.applyIssueWorkflow(ctx, prev, &params, true, false, false, nil, "")
	if err != nil {
		return err
	}
	tx, err := h.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	qtx := h.Queries.WithTx(tx)
	if err := service.WithActorSession(ctx, qtx, service.GovernanceActor{Type: service.GovernanceActorSystem}, pgtype.UUID{}); err != nil {
		return err
	}
	issue, err := qtx.UpdateIssue(ctx, params)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	content := fmt.Sprintf("BLOCKED\n"+
		"Blocker-class: verification\n"+
		"Blocked-from: in_progress\n"+
		"Symptom: %d re-runs in a row ended with the issue still in progress.\n"+
		"Tried: the approaches in the earlier reports on this issue.\n"+
		"Question: what stops this issue from reaching its next step, and what change of approach clears it?\n"+
		"Resume-check: the blocker named in the latest report is cleared\n", maxUnmovedReruns)
	if _, err := h.Queries.CreateComment(ctx, db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     issue.ID,
		WorkspaceID: issue.WorkspaceID,
		AuthorType:  "agent",
		AuthorID:    agentID,
		Content:     content,
		Type:        "comment",
		// The handler is woken by the block below, not a second time by this comment.
		SuppressedAgentIds: []pgtype.UUID{issue.AssigneeID},
	}); err != nil {
		slog.Warn("unmoved run: post blocker report failed", "issue_id", uuidToString(issue.ID), "error", err)
	}

	workspaceID := uuidToString(issue.WorkspaceID)
	h.publish(protocol.EventIssueUpdated, workspaceID, "system", "", map[string]any{
		"issue":              issueToResponse(issue, h.getIssuePrefix(ctx, issue.WorkspaceID)),
		"status_changed":     true,
		"prev_status":        prev.Status,
		"assignee_changed":   issue.AssigneeID != prev.AssigneeID,
		"prev_assignee_type": textToPtr(prev.AssigneeType),
		"prev_assignee_id":   uuidToPtr(prev.AssigneeID),
		"creator_type":       prev.CreatorType,
		"creator_id":         uuidToString(prev.CreatorID),
	})
	if handoff != nil && issue.AssigneeType.String == "agent" {
		if _, err := h.TaskService.EnqueueTaskForIssueWithHandoff(ctx, issue, "", pgtype.UUID{}); err != nil {
			return fmt.Errorf("wake the blocked step's handler: %w", err)
		}
	}
	return nil
}
