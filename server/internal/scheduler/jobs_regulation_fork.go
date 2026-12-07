package scheduler

import (
	"context"
	"time"
)

// RegulationTicker moves workspaces onto the register versions the catalog ships (service.RegulationWatch).
type RegulationTicker interface {
	Tick(ctx context.Context, now time.Time) error
}

// RegulationWatchJob follows the regulation registers every hour. It is a no-op while profession_packs is off, and a
// second run at the same versions changes nothing.
func RegulationWatchJob(watch RegulationTicker) JobSpec {
	return JobSpec{
		Name:              "regulation_watch",
		Cadence:           time.Hour,
		CatchUpMode:       CatchUpLatestOnly,
		CatchUpWindow:     time.Hour,
		RunTimeout:        10 * time.Minute,
		StaleTimeout:      15 * time.Minute,
		HeartbeatInterval: 30 * time.Second,
		AllowStaleReentry: true,
		MaxAttempts:       3,
		RetryBackoff:      []time.Duration{time.Minute, 5 * time.Minute},
		Scopes:            StaticScopes(ScopeGlobal),
		Handler: func(ctx context.Context, in HandlerInput) (HandlerResult, error) {
			return HandlerResult{}, watch.Tick(ctx, time.Now())
		},
	}
}
