package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/testutil"
)

// trialTestWorkspace inserts a workspace with a unique slug and removes its rows after the test.
func trialTestWorkspace(t *testing.T, name string) string {
	t.Helper()
	slug := "trial-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ws := dbfx.Workspace(t, name, slug)
	dbfx.Cleanup(t, `DELETE FROM billing_profile WHERE workspace_id = $1::uuid`, ws)
	dbfx.Cleanup(t, `DELETE FROM workspace_subscription WHERE workspace_id = $1::uuid`, ws)
	dbfx.Cleanup(t, `DELETE FROM workspace WHERE id = $1::uuid`, ws)
	return ws
}

// trialTestUser inserts a user whose trial ends at trialEnd (a SQL expression) and removes it after the test.
func trialTestUser(t *testing.T, name, trialEnd string) string {
	t.Helper()
	id := dbfx.User(t, name, testutil.UniqueEmail("trial-"+strings.ToLower(name)))
	dbfx.Exec(t, `UPDATE "user" SET trial_ends_at = `+trialEnd+` WHERE id = $1::uuid`, id)
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, id)
	return id
}

func extendTrialsCall(t *testing.T, actor string, body map[string]any) *testutil.Response {
	t.Helper()
	req := testutil.JSONRequest(http.MethodPost, "/api/trial-extensions", body)
	req.Header.Set("X-User-ID", actor)
	return testutil.Call(t, testHandler.ExtendUserTrials, req)
}

func trialEndOf(t *testing.T, userID string) time.Time {
	t.Helper()
	var end time.Time
	if err := testPool.QueryRow(context.Background(),
		`SELECT trial_ends_at FROM "user" WHERE id = $1::uuid`, userID).Scan(&end); err != nil {
		t.Fatalf("read trial_ends_at: %v", err)
	}
	return end
}

func TestSignupUserGetsSevenDayTrial(t *testing.T) {
	requireTenantDB(t)

	email := testutil.UniqueEmail("signup-trial")
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)

	before := time.Now()
	user, err := testHandler.createPendingSignupUser(context.Background(), email)
	if err != nil {
		t.Fatalf("createPendingSignupUser: %v", err)
	}
	if !user.TrialEndsAt.Valid {
		t.Fatalf("trial_ends_at: want set for a public signup, got NULL")
	}
	want := before.Add(7 * 24 * time.Hour)
	if d := user.TrialEndsAt.Time.Sub(want); d < -time.Minute || d > time.Minute {
		t.Fatalf("trial_ends_at = %s, want about %s (7 days after registration)", user.TrialEndsAt.Time, want)
	}
	if user.ApprovalStatus != "pending" {
		t.Fatalf("approval_status = %q, want pending", user.ApprovalStatus)
	}
}

func TestGetMeReportsTrialState(t *testing.T) {
	requireTenantDB(t)

	fetchMe := func(userID string) UserResponse {
		t.Helper()
		req := testutil.JSONRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("X-User-ID", userID)
		var resp UserResponse
		testutil.Call(t, testHandler.GetMe, req).Want(http.StatusOK).JSON(&resp)
		return resp
	}

	t.Run("running trial is not expired", func(t *testing.T) {
		user := trialTestUser(t, "Trial Running", "now() + interval '3 days'")
		got := fetchMe(user)
		if got.TrialExpired || got.TrialEndsAt == nil {
			t.Fatalf("trial_expired=%v trial_ends_at=%v, want false and set", got.TrialExpired, got.TrialEndsAt)
		}
	})

	t.Run("ended trial without a paid plan is expired", func(t *testing.T) {
		user := trialTestUser(t, "Trial Ended", "now() - interval '1 day'")
		if got := fetchMe(user); !got.TrialExpired {
			t.Fatalf("trial_expired = false for an ended trial with no paid plan")
		}
	})

	t.Run("ended trial with a paid plan on a member workspace is not expired", func(t *testing.T) {
		user := trialTestUser(t, "Trial Paid", "now() - interval '1 day'")
		ws := trialTestWorkspace(t, "Paid Team")
		dbfx.Member(t, ws, user, "member")
		dbfx.Exec(t, `INSERT INTO workspace_subscription (workspace_id, plan_key, status) VALUES ($1::uuid, 'business', 'active')`, ws)
		if got := fetchMe(user); got.TrialExpired {
			t.Fatalf("trial_expired = true although a member workspace is on a paid plan")
		}
	})

	t.Run("free plan does not count as paid", func(t *testing.T) {
		user := trialTestUser(t, "Trial Free", "now() - interval '1 day'")
		ws := trialTestWorkspace(t, "Free Team")
		dbfx.Member(t, ws, user, "owner")
		dbfx.Exec(t, `INSERT INTO workspace_subscription (workspace_id, plan_key, status) VALUES ($1::uuid, 'free', 'active')`, ws)
		if got := fetchMe(user); !got.TrialExpired {
			t.Fatalf("trial_expired = false although the only workspace is on the free plan")
		}
	})

	t.Run("account without a trial reports no trial", func(t *testing.T) {
		user := dbfx.User(t, "No Trial", testutil.UniqueEmail("trial-none"))
		dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, user)
		got := fetchMe(user)
		if got.TrialExpired || got.TrialEndsAt != nil {
			t.Fatalf("trial_expired=%v trial_ends_at=%v, want false and nil", got.TrialExpired, got.TrialEndsAt)
		}
	})
}

func TestExtendUserTrialsSystemAdminExtendsAnyAccount(t *testing.T) {
	requireTenantDB(t)

	admin := dbfx.User(t, "Trial Sys Admin", testutil.UniqueEmail("trial-sys-admin"))
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, admin)
	dbfx.Exec(t, `INSERT INTO platform_staff (user_id, role) VALUES ($1::uuid, 'system_admin')`, admin)
	dbfx.Cleanup(t, `DELETE FROM platform_staff WHERE user_id = $1::uuid`, admin)

	ended := trialTestUser(t, "Trial Ended Target", "now() - interval '2 days'")
	noTrial := dbfx.User(t, "No Trial Target", testutil.UniqueEmail("trial-no-trial"))
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, noTrial)
	missing := uuid.NewString()

	before := time.Now()
	resp := extendTrialsCall(t, admin, map[string]any{
		"user_ids":     []string{ended, noTrial, missing},
		"days":         30,
		"workspace_id": nil,
	}).Want(http.StatusOK)

	var got extendTrialsResponse
	resp.JSON(&got)
	if len(got.Updated) != 2 {
		t.Fatalf("updated = %+v, want the account with a trial and the account without one", got.Updated)
	}
	newTrial := map[string]bool{}
	for _, u := range got.Updated {
		newTrial[u.UserID] = u.NewTrial
	}
	if newTrial[ended] || !newTrial[noTrial] {
		t.Fatalf("new_trial = %v, want false for the ended trial and true for the account without one", newTrial)
	}
	if len(got.Skipped) != 1 || got.Skipped[0] != missing {
		t.Fatalf("skipped = %v, want only the id with no account", got.Skipped)
	}
	// An ended trial restarts from the extension, and an account with no trial starts
	// one; both end about 30 days from now.
	for _, id := range []string{ended, noTrial} {
		end := trialEndOf(t, id)
		if end.Before(before.Add(29*24*time.Hour)) || end.After(before.Add(31*24*time.Hour)) {
			t.Fatalf("trial_ends_at of %s = %s, want about 30 days from now", id, end)
		}
	}
}

func TestExtendUserTrialsTenantAdminOfVerifiedBusiness(t *testing.T) {
	requireTenantDB(t)

	ws := trialTestWorkspace(t, "Acme Business")
	dbfx.Exec(t, `INSERT INTO billing_profile (workspace_id, account_kind, verified_at) VALUES ($1::uuid, 'business', now())`, ws)

	owner := dbfx.User(t, "Tenant Owner", testutil.UniqueEmail("trial-tenant-owner"))
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, owner)
	dbfx.Member(t, ws, owner, "owner")

	employee := trialTestUser(t, "Employee", "now() + interval '2 days'")
	dbfx.Member(t, ws, employee, "member")

	outsider := trialTestUser(t, "Outsider", "now() + interval '2 days'")

	t.Run("owner extends a member of the business workspace", func(t *testing.T) {
		extendTrialsCall(t, owner, map[string]any{
			"user_ids":     []string{employee},
			"days":         7,
			"workspace_id": ws,
		}).Want(http.StatusOK)
	})

	t.Run("owner starts a trial for a member who has none", func(t *testing.T) {
		noTrial := dbfx.User(t, "Member Without Trial", testutil.UniqueEmail("trial-tenant-notrial"))
		dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, noTrial)
		dbfx.Member(t, ws, noTrial, "member")

		before := time.Now()
		var got extendTrialsResponse
		extendTrialsCall(t, owner, map[string]any{
			"user_ids":     []string{noTrial},
			"days":         7,
			"workspace_id": ws,
		}).Want(http.StatusOK).JSON(&got)
		if len(got.Updated) != 1 || got.Updated[0].UserID != noTrial || !got.Updated[0].NewTrial {
			t.Fatalf("updated = %+v, want the member with new_trial true", got.Updated)
		}
		if len(got.Skipped) != 0 {
			t.Fatalf("skipped = %v, want none", got.Skipped)
		}
		end := trialEndOf(t, noTrial)
		if end.Before(before.Add(6*24*time.Hour)) || end.After(before.Add(8*24*time.Hour)) {
			t.Fatalf("trial_ends_at = %s, want about 7 days from now", end)
		}
	})

	t.Run("an account outside the workspace is refused", func(t *testing.T) {
		resp := extendTrialsCall(t, owner, map[string]any{
			"user_ids":     []string{employee, outsider},
			"days":         7,
			"workspace_id": ws,
		}).Want(http.StatusBadRequest)
		if code := resp.Map()["code"]; code != "trial_target_not_in_workspace" {
			t.Fatalf("code = %v, want trial_target_not_in_workspace", code)
		}
	})

	t.Run("a plain member of the business workspace is refused", func(t *testing.T) {
		member := trialTestUser(t, "Plain Member", "now() + interval '1 day'")
		dbfx.Member(t, ws, member, "member")
		resp := extendTrialsCall(t, member, map[string]any{
			"user_ids":     []string{employee},
			"days":         7,
			"workspace_id": ws,
		}).Want(http.StatusForbidden)
		if code := resp.Map()["code"]; code != "trial_extension_forbidden" {
			t.Fatalf("code = %v, want trial_extension_forbidden", code)
		}
	})

	t.Run("an ordinary account without a workspace is refused", func(t *testing.T) {
		plain := trialTestUser(t, "Individual", "now() - interval '1 day'")
		resp := extendTrialsCall(t, plain, map[string]any{
			"user_ids":     []string{employee},
			"days":         7,
			"workspace_id": nil,
		}).Want(http.StatusForbidden)
		if code := resp.Map()["code"]; code != "trial_extension_forbidden" {
			t.Fatalf("code = %v, want trial_extension_forbidden", code)
		}
	})
}

func TestExtendUserTrialsIndividualWorkspaceRefusesOwner(t *testing.T) {
	requireTenantDB(t)

	ws := trialTestWorkspace(t, "Personal Space")
	owner := dbfx.User(t, "Personal Owner", testutil.UniqueEmail("trial-personal-owner"))
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE id = $1::uuid`, owner)
	dbfx.Member(t, ws, owner, "owner")
	target := trialTestUser(t, "Personal Target", "now() + interval '1 day'")
	dbfx.Member(t, ws, target, "member")

	resp := extendTrialsCall(t, owner, map[string]any{
		"user_ids":     []string{target},
		"days":         7,
		"workspace_id": ws,
	}).Want(http.StatusForbidden)
	if code := resp.Map()["code"]; code != "trial_extension_requires_business" {
		t.Fatalf("code = %v, want trial_extension_requires_business", code)
	}
}
