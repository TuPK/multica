package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/trial"
)

func completeExpiredCall(t *testing.T, userID string, body any) *testutil.Response {
	t.Helper()
	req := testutil.JSONRequest(http.MethodPost, "/api/me/onboarding/complete-expired", body)
	req.Header.Set("X-User-ID", userID)
	return testutil.Call(t, testHandler.CompleteOnboardingTrialExpired, req)
}

func isOnboarded(t *testing.T, userID string) bool {
	t.Helper()
	var onboarded bool
	if err := testPool.QueryRow(context.Background(),
		`SELECT onboarded_at IS NOT NULL FROM "user" WHERE id = $1::uuid`, userID).Scan(&onboarded); err != nil {
		t.Fatalf("read onboarded_at: %v", err)
	}
	return onboarded
}

func TestCompleteOnboardingTrialExpired(t *testing.T) {
	requireTenantDB(t)

	t.Run("an expired account that belongs to the workspace is onboarded", func(t *testing.T) {
		user := trialTestUser(t, "Expired Onboard", "now() - interval '1 day'")
		ws := trialTestWorkspace(t, "Expired Onboard Team")
		dbfx.Member(t, ws, user, "owner")

		var resp UserResponse
		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusOK).JSON(&resp)
		if resp.OnboardedAt == nil {
			t.Fatalf("response onboarded_at = nil, want the completion time")
		}
		if !isOnboarded(t, user) {
			t.Fatalf("onboarded_at is still NULL after the call")
		}
	})

	t.Run("a second call keeps the first completion time", func(t *testing.T) {
		user := trialTestUser(t, "Expired Twice", "now() - interval '1 day'")
		ws := trialTestWorkspace(t, "Expired Twice Team")
		dbfx.Member(t, ws, user, "owner")

		var first, second UserResponse
		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusOK).JSON(&first)
		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusOK).JSON(&second)
		if first.OnboardedAt == nil || second.OnboardedAt == nil || *first.OnboardedAt != *second.OnboardedAt {
			t.Fatalf("onboarded_at changed between calls: %v then %v", first.OnboardedAt, second.OnboardedAt)
		}
	})

	t.Run("an account whose trial is still running is refused", func(t *testing.T) {
		user := trialTestUser(t, "Running Onboard", "now() + interval '3 days'")
		ws := trialTestWorkspace(t, "Running Onboard Team")
		dbfx.Member(t, ws, user, "owner")

		var body map[string]string
		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusForbidden).JSON(&body)
		if body["code"] != trial.CodeNotExpired {
			t.Fatalf("code = %q, want %q", body["code"], trial.CodeNotExpired)
		}
		if isOnboarded(t, user) {
			t.Fatalf("a running trial was marked onboarded")
		}
	})

	t.Run("an account with no trial is refused", func(t *testing.T) {
		user := dbfx.User(t, "No Trial Onboard", testutil.UniqueEmail("trial-onboard-none"))
		dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, user)
		ws := trialTestWorkspace(t, "No Trial Onboard Team")
		dbfx.Member(t, ws, user, "owner")

		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusForbidden)
		if isOnboarded(t, user) {
			t.Fatalf("an account with no trial was marked onboarded")
		}
	})

	t.Run("an ended trial covered by a paid plan is refused", func(t *testing.T) {
		user := trialTestUser(t, "Paid Onboard", "now() - interval '1 day'")
		ws := trialTestWorkspace(t, "Paid Onboard Team")
		dbfx.Member(t, ws, user, "owner")
		dbfx.Exec(t, `INSERT INTO workspace_subscription (workspace_id, plan_key, status) VALUES ($1::uuid, 'business', 'active')`, ws)

		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusForbidden)
		if isOnboarded(t, user) {
			t.Fatalf("an account on a paid plan was marked onboarded")
		}
	})

	t.Run("a workspace the account does not belong to is refused", func(t *testing.T) {
		user := trialTestUser(t, "Outsider Onboard", "now() - interval '1 day'")
		ws := trialTestWorkspace(t, "Someone Else Team")

		completeExpiredCall(t, user, map[string]string{"workspace_id": ws}).Want(http.StatusForbidden)
		if isOnboarded(t, user) {
			t.Fatalf("an account was marked onboarded through a workspace it is not in")
		}
	})

	t.Run("malformed input is a bad request", func(t *testing.T) {
		user := trialTestUser(t, "Bad Input Onboard", "now() - interval '1 day'")

		for name, body := range map[string]string{
			"not json":             `{"workspace_id":`,
			"empty body":           ``,
			"missing workspace_id": `{}`,
			"not a uuid":           `{"workspace_id":"not-a-uuid"}`,
			"wrong type":           `{"workspace_id":42}`,
			"array body":           `[]`,
		} {
			req := httptest.NewRequest(http.MethodPost, "/api/me/onboarding/complete-expired", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-User-ID", user)
			if got := testutil.Call(t, testHandler.CompleteOnboardingTrialExpired, req); got.Code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400 (body %s)", name, got.Code, got.Text())
			}
		}
		if isOnboarded(t, user) {
			t.Fatalf("malformed input marked the account onboarded")
		}
	})

	t.Run("malformed input is refused before the trial state is read", func(t *testing.T) {
		user := trialTestUser(t, "Bad Input Running", "now() + interval '3 days'")
		completeExpiredCall(t, user, map[string]string{"workspace_id": "nope"}).Want(http.StatusBadRequest)
	})
}
