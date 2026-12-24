package main

import (
	"log/slog"

	"github.com/TuPK/multica/server/internal/scheduler"
	"github.com/TuPK/multica/server/internal/service"
)

// registerProjectWatch runs the project watch every minute (docs/specs/project-watch).
// The job does nothing while the project_watch flag is off.
func registerProjectWatch(schedulerMgr *scheduler.Manager, taskSvc *service.TaskService) {
	if err := schedulerMgr.Register(scheduler.ProjectWatchJob(&service.ProjectWatchService{Tasks: taskSvc})); err != nil {
		slog.Error("scheduler: register project watch", "error", err)
	}
}
