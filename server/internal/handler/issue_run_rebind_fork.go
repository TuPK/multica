package handler

import (
	"context"
	"log/slog"

	"github.com/TuPK/multica/server/internal/issueworkflow"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// rebindPendingRuns keeps a run that has not started on the step it will work. An
// assignment made just before the status change stamps the run with the old step; left
// there, the run may not move the issue.
func (h *Handler) rebindPendingRuns(ctx context.Context, prev, issue db.Issue) {
	if prev.Status == issue.Status || issue.AssigneeType.String != "agent" || !issue.AssigneeID.Valid {
		return
	}
	def, _, err := issueworkflow.Resolve(ctx, h.Queries, issueworkflow.RoomIssueOf(issue))
	if err != nil || def == nil {
		return
	}
	step, ok := def.Step(issue.Status)
	if !ok || step.Handler.Type != issueworkflow.HandlerAgent || step.Handler.ID != uuidToString(issue.AssigneeID) {
		return
	}
	if err := h.Queries.RebindPendingHandoffRuns(ctx, db.RebindPendingHandoffRunsParams{
		WorkflowStep: issue.Status,
		IssueID:      issue.ID,
		AgentID:      issue.AssigneeID,
	}); err != nil {
		slog.Warn("workflow: rebind pending runs failed", "issue_id", uuidToString(issue.ID), "error", err)
	}
}
