package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/taskfailure"
)

// A window limit with a known reset is retried, deferred to that reset. The
// retry is claimed when the window reopens, not left failed for a person.
func TestFailTaskWindowLimitResumesAtReset(t *testing.T) {
	f, svc := seedDelegatedFailureFixture(t)
	ctx := context.Background()
	failedID := f.insertWorkerTask(t, "running", "comment", 1, 2)
	raw := "You've hit your 5-hour limit · resets 2:40pm (Asia/Ho_Chi_Minh)"
	reset, ok := taskfailure.ResetTimeFromError(raw, time.Now())
	if !ok {
		t.Fatalf("ResetTimeFromError(%q) found no reset", raw)
	}

	reason := taskfailure.Classify(raw).String()
	if _, err := svc.FailTask(ctx, failedID, raw, "", "", "", reason, false, "", ""); err != nil {
		t.Fatalf("FailTask: %v", err)
	}

	assertWindowResumeRetry(t, f, failedID, reset.Add(windowResumeGrace))
}

// The runtime snapshot is the provider's own report, so it wins over the error
// text. Only blocking windows count, and the latest of them sets the wait.
func TestFailTaskWindowLimitPrefersRuntimeSnapshot(t *testing.T) {
	f, svc := seedDelegatedFailureFixture(t)
	ctx := context.Background()
	failedID := f.insertWorkerTask(t, "running", "comment", 1, 2)

	now := time.Now().UTC()
	sessionReset := now.Add(3 * time.Hour).Truncate(time.Second)
	weeklyReset := now.Add(5 * 24 * time.Hour).Truncate(time.Second)
	snapshot := fmt.Sprintf(`{"status":"rejected","windows":[
		{"kind":"session","used_percent":100,"status":"rejected","resets_at":%q},
		{"kind":"weekly","used_percent":40,"status":"allowed","resets_at":%q}
	],"observed_at":%q}`,
		sessionReset.Format(time.RFC3339), weeklyReset.Format(time.RFC3339), now.Format(time.RFC3339))
	if _, err := f.pool.Exec(ctx, `
		INSERT INTO runtime_rate_limit (runtime_id, workspace_id, snapshot, observed_at)
		VALUES ($1, $2, $3::jsonb, $4)`, f.runtimeID, f.workspaceID, snapshot, now); err != nil {
		t.Fatalf("seed runtime rate limit: %v", err)
	}

	raw := "You've hit your session limit · resets 2pm (UTC)"
	reason := taskfailure.Classify(raw).String()
	if _, err := svc.FailTask(ctx, failedID, raw, "", "", "", reason, false, "", ""); err != nil {
		t.Fatalf("FailTask: %v", err)
	}

	assertWindowResumeRetry(t, f, failedID, sessionReset.Add(windowResumeGrace))
}

// With neither a snapshot nor a readable reset, the retry still waits, for the
// fallback delay rather than failing for a person to rerun.
func TestFailTaskWindowLimitWithoutResetUsesFallbackDelay(t *testing.T) {
	f, svc := seedDelegatedFailureFixture(t)
	ctx := context.Background()
	failedID := f.insertWorkerTask(t, "running", "comment", 1, 2)
	raw := "You've hit your session limit"
	reason := taskfailure.Classify(raw).String()

	if _, err := svc.FailTask(ctx, failedID, raw, "", "", "", reason, false, "", ""); err != nil {
		t.Fatalf("FailTask: %v", err)
	}

	assertWindowResumeRetry(t, f, failedID, time.Now().Add(windowResumeFallbackDelay))
}

// assertWindowResumeRetry checks the one retry a window limit leaves: deferred,
// resume-safe, attached to the failed run, its fire_at within a minute of want.
// A retry replaces the coordinator wake, which only runs when no retry exists.
func assertWindowResumeRetry(t *testing.T, f *delegatedFailureFixture, failedID pgtype.UUID, want time.Time) {
	t.Helper()
	ctx := context.Background()
	var status string
	var fireAt pgtype.Timestamptz
	var attempt, maxAttempts int32
	if err := f.pool.QueryRow(ctx, `
		SELECT status, fire_at, attempt, max_attempts
		FROM agent_task_queue WHERE parent_task_id = $1`, failedID).Scan(&status, &fireAt, &attempt, &maxAttempts); err != nil {
		t.Fatalf("read window resume retry: %v", err)
	}
	if status != "deferred" {
		t.Fatalf("retry status = %q, want deferred", status)
	}
	if !fireAt.Valid {
		t.Fatalf("retry fire_at is NULL, want about %s", want.Format(time.RFC3339))
	}
	if delta := fireAt.Time.Sub(want); delta < -time.Minute || delta > time.Minute {
		t.Fatalf("retry fire_at = %s, want about %s", fireAt.Time.Format(time.RFC3339), want.Format(time.RFC3339))
	}
	if attempt != 2 || maxAttempts != windowResumeMaxAttempts {
		t.Fatalf("retry attempt/max = %d/%d, want 2/%d", attempt, maxAttempts, windowResumeMaxAttempts)
	}

	var coordinatorWakes int
	if err := f.pool.QueryRow(ctx, `
		SELECT count(*) FROM agent_task_queue
		WHERE trigger_evidence_kind = 'delegated_failure' AND trigger_evidence_ref_id = $1`, failedID).Scan(&coordinatorWakes); err != nil {
		t.Fatalf("count coordinator wakes: %v", err)
	}
	if coordinatorWakes != 0 {
		t.Fatalf("coordinator wakes = %d, want 0 while the window retry is pending", coordinatorWakes)
	}
}

func TestWindowLimitResumeRules(t *testing.T) {
	windowText := "You've hit your session limit · resets 2pm (UTC)"
	billingText := "You've hit your monthly usage limit"
	task := func(attempt, maxAttempts int32) db.AgentTaskQueue {
		return db.AgentTaskQueue{Attempt: attempt, MaxAttempts: maxAttempts, IssueID: pgtype.UUID{Valid: true}}
	}
	quota := taskfailure.ReasonAgentProviderQuotaLimit.String()

	if !retryEligible(quota, windowText, task(1, 2)) {
		t.Fatal("window limit at attempt 1 should be retried")
	}
	if !retryEligible(quota, windowText, task(windowResumeMaxAttempts-1, 2)) {
		t.Fatal("window limit below the resume budget should be retried")
	}
	if retryEligible(quota, windowText, task(windowResumeMaxAttempts, 2)) {
		t.Fatal("window limit at the resume budget should not be retried")
	}
	if retryEligible(quota, billingText, task(1, 2)) {
		t.Fatal("billing limit has no reset and should not be retried")
	}
	if got := retryAttemptCeiling(quota, 2); got != windowResumeMaxAttempts {
		t.Fatalf("ceiling for quota = %d, want %d", got, windowResumeMaxAttempts)
	}
	if got := retryAttemptCeiling(quota, 1); got != 1 {
		t.Fatalf("ceiling for a disabled task = %d, want 1", got)
	}
}
