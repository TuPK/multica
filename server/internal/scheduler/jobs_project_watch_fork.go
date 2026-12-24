package scheduler

import (
	"context"
	"time"
)

// ProjectWatcher reads the watched projects and records what stands still.
type ProjectWatcher interface {
	Tick(ctx context.Context) (int, error)
}

// ProjectWatchJob runs the project watch every minute. A missed minute is not made up:
// the next one reads the same state.
func ProjectWatchJob(w ProjectWatcher) JobSpec {
	return JobSpec{
		Name:              "project_watch",
		Cadence:           time.Minute,
		CatchUpMode:       CatchUpLatestOnly,
		CatchUpWindow:     time.Hour,
		RunTimeout:        45 * time.Second,
		StaleTimeout:      2 * time.Minute,
		HeartbeatInterval: 10 * time.Second,
		AllowStaleReentry: true,
		MaxAttempts:       1,
		Scopes:            StaticScopes(ScopeGlobal),
		Handler: func(ctx context.Context, _ HandlerInput) (HandlerResult, error) {
			n, err := w.Tick(ctx)
			return HandlerResult{RowsAffected: int64(n)}, err
		},
	}
}
