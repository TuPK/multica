package handler

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/issueworkflow"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// unmovedRunBrief is the note the assignee gets when its run ended and the issue
// did not move. It tells the agent to change approach, not to stop.
const unmovedRunBrief = "Your previous run ended, but this issue is still in progress and nothing on it moved. " +
	"Do not stop, and do not wait for anyone to choose the next step. Read the acceptance criteria and the " +
	"comments of your earlier runs to see which approaches you already tried. Choose an approach you have not " +
	"tried, as the SDLC development skill describes under \"When a check fails or gives no evidence\", and keep " +
	"going until each criterion passes on evidence or a check proves it false."

// maxUnmovedReruns bounds consecutive re-runs. A large issue may need several runs
// before it moves, so the bound is generous; past it the issue is blocked and the
// handler of the blocked step takes over.
const maxUnmovedReruns = 5

// reconcileUnmovedWorkflowRun re-runs the step's handler when its run completed
// without moving the issue. The step's move is the only signal that work
// advanced, so a run that left the issue untouched is run again with a brief to
// try a different approach. Only an agent that is the handler of the issue's
// current workflow step qualifies; a plain issue may legitimately stay in progress.
func (h *Handler) reconcileUnmovedWorkflowRun(ctx context.Context, task *db.AgentTaskQueue) {
	if task == nil || !task.IssueID.Valid || !task.AgentID.Valid {
		return
	}
	issue, err := h.Queries.GetIssue(ctx, task.IssueID)
	if err != nil {
		slog.Warn("unmoved run: load issue failed", "issue_id", util.UUIDToString(task.IssueID), "error", err)
		return
	}
	if issue.Status != "in_progress" || issue.AssigneeType.String != "agent" || issue.AssigneeID != task.AgentID {
		return
	}
	def, _, err := issueworkflow.Resolve(ctx, h.Queries, issueworkflow.RoomIssueOf(issue))
	if err != nil {
		slog.Warn("unmoved run: load workflow failed", "issue_id", util.UUIDToString(issue.ID), "error", err)
		return
	}
	// The step's handler is the one who must move the issue; re-run only that agent.
	if def == nil {
		return
	}
	step, ok := def.Step(issue.Status)
	if !ok || step.Handler.Type != issueworkflow.HandlerAgent || step.Handler.ID != util.UUIDToString(task.AgentID) {
		return
	}
	// A squad request and a parent waiting on sub-issues are advanced by their own
	// flows; re-running their assignee here would repeat work that is not stalled.
	if h.isSquadRequest(ctx, issue) {
		return
	}
	children, err := h.Queries.ListChildIssues(ctx, issue.ID)
	if err != nil || len(children) > 0 {
		return
	}
	// An action on the issue waits for a person's decision, or was declined by one: the run ended
	// on purpose. Re-running would declare the same action again and wait again, forever.
	held, err := h.Queries.ListHeldEffectIntentsForIssue(ctx, db.ListHeldEffectIntentsForIssueParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID})
	if err != nil || len(held) > 0 {
		return
	}
	reruns, err := h.unmovedReruns(ctx, issue.ID, task.AgentID)
	if err != nil {
		slog.Warn("unmoved run: count re-runs failed", "issue_id", util.UUIDToString(issue.ID), "error", err)
		return
	}
	if reruns >= maxUnmovedReruns {
		if err := h.blockUnmovedIssue(ctx, issue, task.AgentID); err != nil {
			slog.Warn("unmoved run: block issue failed", "issue_id", util.UUIDToString(issue.ID), "error", err)
		}
		return
	}
	if _, err := h.TaskService.EnqueueTaskForIssueWithHandoff(ctx, issue, unmovedRunBrief, pgtype.UUID{}); err != nil {
		slog.Warn("unmoved run: re-run enqueue failed", "issue_id", util.UUIDToString(issue.ID), "error", err)
		return
	}
	slog.Info("unmoved run: assignee re-run with a different-approach brief", "issue_id", util.UUIDToString(issue.ID), "agent_id", util.UUIDToString(task.AgentID))
}
