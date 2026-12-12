package handler

import (
	"log/slog"
	"net/http"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5/pgtype"
)

// applyProjectStatusRuns applies the run side of a project status change.
// Stop (paused) cancels the project's active runs and records them; Start
// (in_progress) resumes the recorded ones. Leaving paused any other way drops
// the record, so a later Start does not resume stale runs.
func (h *Handler) applyProjectStatusRuns(r *http.Request, prev, project db.Project) {
	if prev.Status == project.Status {
		return
	}
	ctx := r.Context()
	workspaceID := uuidToString(project.WorkspaceID)
	actorType, actorID := h.resolveActor(r, requestUserID(r), workspaceID)

	switch project.Status {
	case "paused":
		actor := h.taskCancellationActor(ctx, actorType, actorID)
		if err := h.TaskService.StopProjectRuns(ctx, project, actor); err != nil {
			slog.Error("project stop: record stopped runs failed",
				"project_id", uuidToString(project.ID), "error", err)
		}
	case "in_progress":
		if len(project.ResumeTaskIds) == 0 {
			return
		}
		originatorUserID := h.invokeOriginatorFromRequest(r, actorType, actorID)
		canInvoke := func(agent db.Agent) bool {
			return h.canInvokeAgent(ctx, agent, actorType, actorID, originatorUserID, workspaceID)
		}
		if err := h.TaskService.ResumeProjectRuns(ctx, project, memberActorUserID(actorType, actorID), canInvoke); err != nil {
			slog.Error("project start: resume stopped runs failed",
				"project_id", uuidToString(project.ID), "error", err)
		}
	default:
		if len(project.ResumeTaskIds) == 0 {
			return
		}
		if err := h.Queries.SetProjectResumeTaskIDs(ctx, db.SetProjectResumeTaskIDsParams{
			ID:      project.ID,
			TaskIds: []pgtype.UUID{},
		}); err != nil {
			slog.Error("project status: clear stopped runs failed",
				"project_id", uuidToString(project.ID), "error", err)
		}
	}
}
