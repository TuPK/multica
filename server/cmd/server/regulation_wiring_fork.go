package main

import (
	"log/slog"

	"github.com/TuPK/multica/server/internal/scheduler"
	"github.com/TuPK/multica/server/internal/service"
)

// registerRegulationJobs registers the hourly job that follows the regulation registers (profession packs, spec 6).
func registerRegulationJobs(mgr *scheduler.Manager, watch *service.RegulationWatch) {
	if watch == nil {
		return
	}
	if err := mgr.Register(scheduler.RegulationWatchJob(watch)); err != nil {
		slog.Error("scheduler: register regulation watch", "error", err)
	}
}
