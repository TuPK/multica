package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/taskfailure"
)

// A subscription usage window (Claude Code's 5-hour or weekly limit) reopens on
// a known time. A run that hits it is resumed at that time instead of being
// left failed for a person to retry by hand. Billing and balance limits have no
// reset and never take this path; see taskfailure.IsWindowLimit.
const (
	// windowResumeGrace is how long after the reported reset the retry waits, so
	// the provider has reopened the window before the run claims it again.
	windowResumeGrace = 2 * time.Minute
	// windowResumeFallbackDelay is used when the reset cannot be read from the
	// runtime snapshot or the error text. Each retry that hits the limit again
	// spends one attempt, so the budget below bounds this wait.
	windowResumeFallbackDelay = time.Hour
	// windowResumeMaxAttempts bounds one chain of window resumes. A weekly limit
	// can hold a run for days, so this is wider than the generic ceiling.
	windowResumeMaxAttempts = 8
	// windowResumeMaxWait rejects a reset further away than the longest window
	// (weekly). A reset beyond it is not trusted and the fallback applies.
	windowResumeMaxWait = 8 * 24 * time.Hour
)

// windowLimitResumable reports whether a failed run is a subscription window
// limit that the platform should resume once the window reopens.
func windowLimitResumable(failureReason, errMsg string) bool {
	return failureReason == string(taskfailure.ReasonAgentProviderQuotaLimit) &&
		taskfailure.IsWindowLimit(errMsg)
}

// autoRetryReason reports whether a failure reason takes the automatic retry
// path: the infrastructure reasons in retryableReasons, plus window limits.
func autoRetryReason(failureReason, errMsg string) bool {
	return retryableReasons[failureReason] || windowLimitResumable(failureReason, errMsg)
}

// retryFireAt returns when the automatic retry of parent becomes claimable. The
// zero value means the retry is queued at once.
func (s *TaskService) retryFireAt(ctx context.Context, parent db.AgentTaskQueue, failureReason, errMsg string, now time.Time) pgtype.Timestamptz {
	if windowLimitResumable(failureReason, errMsg) {
		return pgtype.Timestamptz{Time: s.windowResumeAt(ctx, parent, errMsg, now), Valid: true}
	}
	if delay := retryDelayForAttempt(failureReason, parent.Attempt); delay > 0 {
		return pgtype.Timestamptz{Time: now.Add(delay), Valid: true}
	}
	return pgtype.Timestamptz{}
}

// windowResumeAt picks the resume time for a window limit. The runtime's
// rate-limit snapshot, which the daemon fills from the CLI's own report, is the
// source of truth. The error text is the fallback, and the fallback delay is
// the last resort.
func (s *TaskService) windowResumeAt(ctx context.Context, parent db.AgentTaskQueue, errMsg string, now time.Time) time.Time {
	reset, ok := s.runtimeWindowReset(ctx, parent.RuntimeID, now)
	if !ok {
		reset, ok = taskfailure.ResetTimeFromError(errMsg, now)
	}
	if !ok || reset.Sub(now) > windowResumeMaxWait {
		return now.Add(windowResumeFallbackDelay)
	}
	return reset.Add(windowResumeGrace)
}

// runtimeWindowReset returns the latest reset among the runtime's windows that
// are blocking now (rejected, or at 100%). The account stays blocked until the
// last of them reopens. A missing snapshot is normal, for example on an API-key
// account or a CLI that reports no limits, and returns false.
func (s *TaskService) runtimeWindowReset(ctx context.Context, runtimeID pgtype.UUID, now time.Time) (time.Time, bool) {
	if !runtimeID.Valid {
		return time.Time{}, false
	}
	row, err := s.Queries.GetRuntimeRateLimit(ctx, runtimeID)
	if err != nil {
		return time.Time{}, false
	}
	var snapshot struct {
		Windows []struct {
			UsedPercent *float64   `json:"used_percent"`
			ResetsAt    *time.Time `json:"resets_at"`
			Status      string     `json:"status"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return time.Time{}, false
	}
	var latest time.Time
	for _, w := range snapshot.Windows {
		blocking := w.Status == "rejected" || (w.UsedPercent != nil && *w.UsedPercent >= 100)
		if !blocking || w.ResetsAt == nil || !w.ResetsAt.After(now) {
			continue
		}
		if w.ResetsAt.After(latest) {
			latest = *w.ResetsAt
		}
	}
	return latest, !latest.IsZero()
}
