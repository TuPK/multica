package scheduler

import (
	"context"
	"time"
)

// JobNameJobNoticeDispatch is the canonical name used in audit rows. Stable
// across releases.
const JobNameJobNoticeDispatch = "job_notice_dispatch"

// JobNoticeDeliverer sends the job notices that are due.
type JobNoticeDeliverer interface {
	Deliver(ctx context.Context) error
}

// JobNoticeDispatchJob sends the notices that a job needs its requester or is
// done (phase 3 spec 5.3). It runs every 30 seconds, so a notice reaches the chat
// within a minute of the status change, and a notice that is backing off or held
// for quiet hours is picked up when it is due.
//
// Retries are the rows' own schedule, not the scheduler's: a row that fails is
// rescheduled in the table, so MaxAttempts stays at one. A run that is cut short
// leaves its unsent rows on their lease, and the next run takes them.
func JobNoticeDispatchJob(deliverer JobNoticeDeliverer) JobSpec {
	return JobSpec{
		Name:              JobNameJobNoticeDispatch,
		Cadence:           30 * time.Second,
		CatchUpMode:       CatchUpLatestOnly,
		CatchUpWindow:     time.Hour,
		RunTimeout:        5 * time.Minute,
		StaleTimeout:      6 * time.Minute,
		HeartbeatInterval: 30 * time.Second,
		AllowStaleReentry: true,
		MaxAttempts:       1,
		Scopes:            StaticScopes(ScopeGlobal),
		Handler: func(ctx context.Context, _ HandlerInput) (HandlerResult, error) {
			return HandlerResult{}, deliverer.Deliver(ctx)
		},
	}
}
