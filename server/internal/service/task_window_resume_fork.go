package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/taskfailure"
)

// A run that hits a usage limit which resets on its own is resumed at the reset
// instead of being left failed for a person to retry by hand. Billing and
// balance limits have no reset and never take this path.
const (
	// windowResumeGrace is how long after the reported reset the retry waits, so
	// the provider has reopened the window before the run claims it again.
	windowResumeGrace = 2 * time.Minute
	// windowResumeFallbackDelay is used when a reset cannot be read from the
	// runtime snapshot, the error text or a stated retry delay. Each retry that
	// hits the limit again spends one attempt, so the budget bounds this wait.
	windowResumeFallbackDelay = time.Hour
	// windowResumeMaxAttempts bounds one chain of resumes. A weekly limit can
	// hold a run for days, so this is wider than the generic ceiling.
	windowResumeMaxAttempts = 8
	// windowResumeMaxWait rejects a reset further away than the longest
	// subscription window (weekly). A reset beyond it is not trusted.
	windowResumeMaxWait = 8 * 24 * time.Hour
)

// Provider names as stored in agent_runtime.provider.
const (
	providerKiro        = "kiro"
	providerAntigravity = "antigravity"
)

// resumeKind says how a failed run's usage limit reopens.
type resumeKind int

const (
	// resumeNone: the failure is not a resumable limit.
	resumeNone resumeKind = iota
	// resumeWindow: a subscription usage window (Claude Code 5-hour or weekly,
	// Codex usage). Its reset is in the runtime snapshot or the error text.
	resumeWindow
	// resumeMonthly: Kiro's credits, which the platform reopens at the start of
	// the next month. The message does not name the reset, so the calendar does.
	resumeMonthly
	// resumeTransient: a Gemini-style rejection (RESOURCE_EXHAUSTED, 429) from
	// Antigravity. It clears after the delay the CLI states, if it states one.
	resumeTransient
)

// providerDependentReason reports whether the resume decision needs the
// runtime's provider. Only limit reasons do, so other failures skip the lookup.
func providerDependentReason(failureReason string) bool {
	return failureReason == string(taskfailure.ReasonAgentProviderQuotaLimit) ||
		failureReason == string(taskfailure.ReasonAgentProviderCapacityOrRateLimit)
}

// resumeKindFor classifies a failure by reason, runtime provider and message.
// Billing and balance limits return resumeNone for every provider except Kiro,
// whose credit messages carry the same words; for Kiro every quota failure is
// treated as a monthly credit limit.
func resumeKindFor(failureReason, provider, errMsg string) resumeKind {
	quota := failureReason == string(taskfailure.ReasonAgentProviderQuotaLimit)
	capacity := failureReason == string(taskfailure.ReasonAgentProviderCapacityOrRateLimit)
	switch {
	case quota && provider == providerKiro:
		return resumeMonthly
	case quota && taskfailure.IsWindowLimit(errMsg):
		return resumeWindow
	case (quota || capacity) && provider == providerAntigravity && taskfailure.IsTransientExhaustion(errMsg):
		return resumeTransient
	}
	return resumeNone
}

// autoRetryReason reports whether a failure takes the automatic retry path: an
// infrastructure reason in retryableReasons, or a resumable usage limit.
func autoRetryReason(failureReason, errMsg, provider string) bool {
	return retryableReasons[failureReason] || resumeKindFor(failureReason, provider, errMsg) != resumeNone
}

// runtimeProviderForFailure returns the provider of the runtime a failed run
// used, or "" when the reason does not depend on it or the lookup fails.
func runtimeProviderForFailure(ctx context.Context, q *db.Queries, failureReason string, runtimeID pgtype.UUID) string {
	if !providerDependentReason(failureReason) || !runtimeID.Valid {
		return ""
	}
	rt, err := q.GetAgentRuntime(ctx, runtimeID)
	if err != nil {
		return ""
	}
	return rt.Provider
}

// runtimeProviderForTask is runtimeProviderForFailure for a task row that is
// not loaded yet. The task is read only when the reason depends on the provider.
func runtimeProviderForTask(ctx context.Context, q *db.Queries, failureReason string, taskID pgtype.UUID) string {
	if !providerDependentReason(failureReason) {
		return ""
	}
	task, err := q.GetAgentTask(ctx, taskID)
	if err != nil {
		return ""
	}
	return runtimeProviderForFailure(ctx, q, failureReason, task.RuntimeID)
}

// retryFireAt returns when the automatic retry of parent becomes claimable. The
// zero value means the retry is queued at once.
func (s *TaskService) retryFireAt(ctx context.Context, parent db.AgentTaskQueue, provider, failureReason, errMsg string, now time.Time) pgtype.Timestamptz {
	if kind := resumeKindFor(failureReason, provider, errMsg); kind != resumeNone {
		return pgtype.Timestamptz{Time: s.resumeAt(ctx, kind, parent, errMsg, now), Valid: true}
	}
	if delay := retryDelayForAttempt(failureReason, parent.Attempt); delay > 0 {
		return pgtype.Timestamptz{Time: now.Add(delay), Valid: true}
	}
	return pgtype.Timestamptz{}
}

// resumeAt picks the resume time for a resumable limit.
func (s *TaskService) resumeAt(ctx context.Context, kind resumeKind, parent db.AgentTaskQueue, errMsg string, now time.Time) time.Time {
	switch kind {
	case resumeWindow:
		reset, ok := s.runtimeWindowReset(ctx, parent.RuntimeID, now)
		if !ok {
			reset, ok = taskfailure.ResetTimeFromError(errMsg, now)
		}
		if !ok || reset.Sub(now) > windowResumeMaxWait {
			return now.Add(windowResumeFallbackDelay)
		}
		return reset.Add(windowResumeGrace)
	case resumeMonthly:
		utc := now.UTC()
		return time.Date(utc.Year(), utc.Month()+1, 1, 0, 0, 0, 0, time.UTC).Add(windowResumeGrace)
	case resumeTransient:
		if delay, ok := taskfailure.RetryDelayFromError(errMsg); ok && delay <= windowResumeMaxWait {
			return now.Add(delay + windowResumeGrace)
		}
		return now.Add(windowResumeFallbackDelay)
	}
	return now.Add(windowResumeFallbackDelay)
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
