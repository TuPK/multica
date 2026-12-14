package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// VerdictReasonProjectPaused holds a routine or delegated run on an issue of a
// paused project: the wakeup waits at its tick, and a queued run stays queued at
// claim. A person's comment, assignment or manual run is not held, as for a paused
// company (see companyVerdict).
const VerdictReasonProjectPaused = "project_paused"

// projectPauseHolds reports whether the issue's project is paused and holds a run
// of class.
func projectPauseHolds(ctx context.Context, q *db.Queries, issue db.Issue, class RunClass) (bool, error) {
	if !issue.ProjectID.Valid || (class != RunClassRoutine && class != RunClassDelegated) {
		return false, nil
	}
	project, err := q.GetProjectInWorkspace(ctx, db.GetProjectInWorkspaceParams{ID: issue.ProjectID, WorkspaceID: issue.WorkspaceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load project for run hold: %w", err)
	}
	return project.Status == "paused", nil
}

// taskProjectPauseHolds is projectPauseHolds for a queued task at claim time.
func taskProjectPauseHolds(ctx context.Context, q *db.Queries, ws pgtype.UUID, task db.AgentTaskQueue, class RunClass) (bool, error) {
	if !task.IssueID.Valid || (class != RunClassRoutine && class != RunClassDelegated) {
		return false, nil
	}
	issue, err := q.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: task.IssueID, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load issue for project hold: %w", err)
	}
	return projectPauseHolds(ctx, q, issue, class)
}
