package scheduler

import (
	"context"
	"time"
)

// StepIngester writes the step records of completed agent tasks (durable plan Phase 0).
type StepIngester interface {
	Ingest(ctx context.Context) (int, error)
}

// DurableStepJob records one step per completed agent task, each minute. Runs that find
// nothing new write nothing.
func DurableStepJob(ingester StepIngester) JobSpec {
	return JobSpec{
		Name: "durable_step_ingest", Cadence: time.Minute, CatchUpMode: CatchUpLatestOnly, CatchUpWindow: time.Hour,
		RunTimeout: 50 * time.Second, StaleTimeout: 2 * time.Minute, HeartbeatInterval: 10 * time.Second,
		AllowStaleReentry: true, MaxAttempts: 1, Scopes: StaticScopes(ScopeGlobal),
		Handler: func(ctx context.Context, _ HandlerInput) (HandlerResult, error) {
			_, err := ingester.Ingest(ctx)
			return HandlerResult{}, err
		},
	}
}
