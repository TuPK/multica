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

	if !retryEligible(quota, windowText, "", task(1, 2)) {
		t.Fatal("window limit at attempt 1 should be retried")
	}
	if !retryEligible(quota, windowText, "", task(windowResumeMaxAttempts-1, 2)) {
		t.Fatal("window limit below the resume budget should be retried")
	}
	if retryEligible(quota, windowText, "", task(windowResumeMaxAttempts, 2)) {
		t.Fatal("window limit at the resume budget should not be retried")
	}
	if retryEligible(quota, billingText, "", task(1, 2)) {
		t.Fatal("billing limit has no reset and should not be retried")
	}
	if got := retryAttemptCeiling(quota, 2); got != windowResumeMaxAttempts {
		t.Fatalf("ceiling for quota = %d, want %d", got, windowResumeMaxAttempts)
	}
	if got := retryAttemptCeiling(quota, 1); got != 1 {
		t.Fatalf("ceiling for a disabled task = %d, want 1", got)
	}
}

// Each runtime family has its own limit wording and reset source. The decision
// depends on the runtime provider, so the same text can resume on one runtime and
// stay failed on another.
func TestResumeKindByProvider(t *testing.T) {
	quota := taskfailure.ReasonAgentProviderQuotaLimit.String()
	capacity := taskfailure.ReasonAgentProviderCapacityOrRateLimit.String()
	cases := []struct {
		name     string
		reason   string
		provider string
		err      string
		want     resumeKind
	}{
		{"claude window", quota, "claude", "You've hit your 5-hour limit · resets 2pm (UTC)", resumeWindow},
		{"codex usage window", quota, "codex", "You've hit your usage limit. Upgrade to Plus to continue using Codex, or try again later.", resumeWindow},
		{"codex billing stays failed", quota, "codex", "You've hit your monthly usage limit", resumeNone},
		{"kiro credits are monthly", quota, providerKiro, "Credits exhausted for this billing period", resumeMonthly},
		{"agy exhaustion is transient", quota, providerAntigravity, "RESOURCE_EXHAUSTED: Quota exceeded for quota group", resumeTransient},
		{"agy third-party quota is transient", quota, providerAntigravity, "Third-party quota reached. Resets in 106h57m50s.", resumeTransient},
		{"agy 429 is transient", capacity, providerAntigravity, "API error (attempt 3): request failed: 429 Too Many Requests", resumeTransient},
		{"agy billing stays failed", quota, providerAntigravity, "RESOURCE_EXHAUSTED: insufficient credits", resumeNone},
		{"429 on claude is not resumed", capacity, "claude", "API error (attempt 3): request failed: 429 Too Many Requests", resumeNone},
		{"agy capacity is not resumed", capacity, providerAntigravity, "model capacity exhausted, retry later", resumeNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resumeKindFor(tc.reason, tc.provider, tc.err); got != tc.want {
				t.Fatalf("resumeKindFor(%s, %s, %q) = %d, want %d", tc.reason, tc.provider, tc.err, got, tc.want)
			}
		})
	}
}

// Kiro credits reopen at the start of the next month (UTC), so the retry waits
// for that date rather than the one-hour fallback.
func TestFailTaskKiroCreditLimitResumesNextMonth(t *testing.T) {
	f, svc := seedDelegatedFailureFixture(t)
	ctx := context.Background()
	setRuntimeProvider(t, f, providerKiro)
	failedID := f.insertWorkerTask(t, "running", "comment", 1, 2)
	raw := "Credits exhausted for this billing period"
	reason := taskfailure.Classify(raw).String()

	if _, err := svc.FailTask(ctx, failedID, raw, "", "", "", reason, false, "", ""); err != nil {
		t.Fatalf("FailTask: %v", err)
	}

	now := time.Now().UTC()
	nextMonth := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	assertWindowResumeRetry(t, f, failedID, nextMonth.Add(windowResumeGrace))
}

// Antigravity's rate or quota rejection resumes after the reset the CLI states.
func TestFailTaskAntigravityExhaustionResumesAfterStatedDelay(t *testing.T) {
	f, svc := seedDelegatedFailureFixture(t)
	ctx := context.Background()
	setRuntimeProvider(t, f, providerAntigravity)
	failedID := f.insertWorkerTask(t, "running", "comment", 1, 2)
	// The wording agy reported in production for a third-party model quota.
	raw := `Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 106h57m50s. AGY_ERROR: {"short_error":"RESOURCE_EXHAUSTED (code 429): Third-party quota reached.","status":"RESOURCE_EXHAUSTED","error_code":429}`
	reason := taskfailure.Classify(raw).String()

	if _, err := svc.FailTask(ctx, failedID, raw, "", "", "", reason, false, "", ""); err != nil {
		t.Fatalf("FailTask: %v", err)
	}

	assertWindowResumeRetry(t, f, failedID, time.Now().Add(106*time.Hour+57*time.Minute+50*time.Second+windowResumeGrace))
}

func setRuntimeProvider(t *testing.T, f *delegatedFailureFixture, provider string) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE agent_runtime SET provider = $2 WHERE id = $1`, f.runtimeID, provider); err != nil {
		t.Fatalf("set runtime provider: %v", err)
	}
}
