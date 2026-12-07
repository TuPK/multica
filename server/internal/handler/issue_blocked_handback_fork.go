package handler

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/issueworkflow"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// blockedHandbackBrief is the note the handler of the blocked step gets when another agent's run
// ended on the issue while it still sits at blocked. The issue is the handler's to move on.
const blockedHandbackBrief = "Another agent's run just ended on this issue, and the issue is still at Blocked. " +
	"Read the newest comments to see what that run did, for example an action a person approved and the agent then carried out. " +
	"Then do the lead's Blocked work: check the blocker is cleared, and resume the issue at its Blocked-from status " +
	"so the next role runs. Do not wait for a person."

// handBackBlockedIssueAfterRun wakes the handler of the blocked step when a run by a different agent
// ended and left the issue at blocked. Without it the issue stays parked: the handler ran once when the
// issue entered blocked, a person's approval or comment then woke the agent that declared the action
// (not the handler), that agent finished and, by design, did not move the issue, and nothing woke the
// handler again.
//
// It stays quiet while something else explains the wait: an open blocker (its own wakeup rule fires when
// the blockers end), an action held or declined by a person, a handler that already has a live run, or a
// handler that has run since this run started (it saw this run's result).
func (h *Handler) handBackBlockedIssueAfterRun(ctx context.Context, task *db.AgentTaskQueue) {
	if task == nil || !task.IssueID.Valid || !task.AgentID.Valid {
		return
	}
	issue, err := h.Queries.GetIssue(ctx, task.IssueID)
	if err != nil {
		slog.Warn("blocked handback: load issue failed", "issue_id", util.UUIDToString(task.IssueID), "error", err)
		return
	}
	if issue.Status != issuestatus.Blocked || issue.AssigneeType.String != "agent" || !issue.AssigneeID.Valid || issue.AssigneeID == task.AgentID {
		return
	}
	def, _, err := issueworkflow.Resolve(ctx, h.Queries, issueworkflow.RoomIssueOf(issue))
	if err != nil || def == nil {
		return
	}
	step, ok := def.Step(issuestatus.Blocked)
	if !ok || step.Handler.Type != issueworkflow.HandlerAgent || step.Handler.ID != util.UUIDToString(issue.AssigneeID) {
		return
	}
	if h.isSquadRequest(ctx, issue) {
		return
	}
	if open, err := h.Queries.HasOpenIssueBlockers(ctx, db.HasOpenIssueBlockersParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID}); err != nil || open {
		return
	}
	if held, err := h.Queries.ListHeldEffectIntentsForIssue(ctx, db.ListHeldEffectIntentsForIssueParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID}); err != nil || len(held) > 0 {
		return
	}
	if active, err := h.Queries.HasActiveTaskForIssueAndAgent(ctx, db.HasActiveTaskForIssueAndAgentParams{IssueID: issue.ID, AgentID: issue.AssigneeID}); err != nil || active {
		return
	}
	since := task.CreatedAt
	if task.StartedAt.Valid {
		since = task.StartedAt
	}
	tasks, err := h.Queries.ListTasksByIssue(ctx, issue.ID)
	if err != nil {
		return
	}
	for _, t := range tasks {
		if t.AgentID == issue.AssigneeID && !t.CreatedAt.Time.Before(since.Time) {
			return
		}
	}
	if _, err := h.TaskService.EnqueueTaskForIssueWithHandoff(ctx, issue, blockedHandbackBrief, pgtype.UUID{}); err != nil {
		slog.Warn("blocked handback: enqueue failed", "issue_id", util.UUIDToString(issue.ID), "error", err)
		return
	}
	slog.Info("blocked handback: handler woken after another agent's run", "issue_id", util.UUIDToString(issue.ID), "handler_id", util.UUIDToString(issue.AssigneeID))
}
