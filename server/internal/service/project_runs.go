package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5/pgtype"
)

// StopProjectRuns cancels every active run on the project's issues and keeps
// their ids on the project, so ResumeProjectRuns can continue them. Each run
// goes through CancelTaskByUser, the same path as cancelling it from its issue,
// so agent status and task:cancelled events stay consistent.
func (s *TaskService) StopProjectRuns(ctx context.Context, project db.Project, actor TaskCancellationActor) error {
	active, err := s.Queries.ListActiveAgentTasksByProject(ctx, project.ID)
	if err != nil {
		return fmt.Errorf("list project runs: %w", err)
	}
	// A run may finish between the list and the cancel. It is then already
	// settled, so it is not recorded for resume.
	stopped := make([]pgtype.UUID, 0, len(active))
	for _, task := range active {
		if _, err := s.CancelTaskByUser(ctx, task.ID, actor); err != nil {
			slog.Warn("project stop: cancel run failed",
				"project_id", util.UUIDToString(project.ID),
				"task_id", util.UUIDToString(task.ID),
				"error", err)
			continue
		}
		stopped = append(stopped, task.ID)
	}
	return s.Queries.SetProjectResumeTaskIDs(ctx, db.SetProjectResumeTaskIDsParams{
		ID:      project.ID,
		TaskIds: stopped,
	})
}

// ResumeProjectRuns re-runs each issue whose run StopProjectRuns cancelled, continuing
// the agent's session from that run, then clears the record. An issue that is
// done or closed, or whose run can no longer be repeated, is skipped; the rest
// still resume.
func (s *TaskService) ResumeProjectRuns(ctx context.Context, project db.Project, actorUserID pgtype.UUID, canInvoke func(agent db.Agent) bool) error {
	for _, taskID := range project.ResumeTaskIds {
		source, err := s.Queries.GetAgentTask(ctx, taskID)
		if err != nil || !source.IssueID.Valid {
			slog.Warn("project start: stopped run no longer loads",
				"project_id", util.UUIDToString(project.ID),
				"task_id", util.UUIDToString(taskID),
				"error", err)
			continue
		}
		issue, err := s.Queries.GetIssue(ctx, source.IssueID)
		if err != nil {
			slog.Warn("project start: load issue failed",
				"project_id", util.UUIDToString(project.ID),
				"issue_id", util.UUIDToString(source.IssueID),
				"error", err)
			continue
		}
		category, err := issuestatus.CategoryWithError(ctx, s.Queries, issue.WorkspaceID, issue.Status)
		if err != nil {
			return fmt.Errorf("resolve issue status: %w", err)
		}
		if category == issuestatus.CategoryDone || category == issuestatus.CategoryClosed {
			continue
		}
		if _, err := s.RerunIssue(ctx, issue.ID, source.ID, pgtype.UUID{}, actorUserID, false, canInvoke); err != nil {
			slog.Warn("project start: resume run failed",
				"project_id", util.UUIDToString(project.ID),
				"issue_id", util.UUIDToString(issue.ID),
				"task_id", util.UUIDToString(source.ID),
				"error", err)
		}
	}
	// A non-nil empty slice: a nil one would encode as NULL, which the column rejects.
	return s.Queries.SetProjectResumeTaskIDs(ctx, db.SetProjectResumeTaskIDsParams{
		ID:      project.ID,
		TaskIds: []pgtype.UUID{},
	})
}
