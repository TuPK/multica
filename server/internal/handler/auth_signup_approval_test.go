package handler

import (
	"context"
	"github.com/multica-ai/multica/server/internal/auth"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/planlimit"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// signupHandler is the login handler with public signup open or closed.
func signupHandler(t *testing.T, open bool) *Handler {
	t.Helper()
	h := loginHandler(t)
	h.cfg.AllowSignup = open
	return h
}

// storeLoginCode stores a valid email code, so VerifyCode can be reached
// without sending mail.
func storeLoginCode(t *testing.T, h *Handler, email, code string) {
	t.Helper()
	if _, err := h.Queries.CreateVerificationCode(context.Background(), db.CreateVerificationCodeParams{
		Email:     email,
		CodeHash:  auth.HashVerificationCode(email, code),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(10 * time.Minute), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
}

func approvalStatusOf(t *testing.T, email string) string {
	t.Helper()
	var status string
	dbfx.QueryRow(t, `SELECT approval_status FROM "user" WHERE email = $1`, email).Scan(&status)
	return status
}

// With signup open, a first sign-in creates the account pending operator
// approval. The response carries the status so the app shows the waiting screen.
func TestPublicSignupCreatesPendingUserAndSignsIn(t *testing.T) {
	email := testutil.UniqueEmail("signup-pending")
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, true)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", sendCodeBody(email))).Want(http.StatusOK)
	storeLoginCode(t, h, email, "424242")
	resp := testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", map[string]string{"email": email, "code": "424242"})).Want(http.StatusOK).Map()

	if got := approvalStatusOf(t, email); got != "pending" {
		t.Fatalf("approval_status = %q, want pending", got)
	}
	user, _ := resp["user"].(map[string]any)
	if user["approval_status"] != "pending" {
		t.Fatalf("response approval_status = %v, want pending", user["approval_status"])
	}
	if token, _ := resp["token"].(string); token == "" {
		t.Fatal("a pending user must still receive a session token for the waiting screen")
	}
}

// Signup closed keeps the old refusal: no code is stored and no account is created.
func TestSignupClosedRefusesNewEmail(t *testing.T) {
	email := testutil.UniqueEmail("signup-closed")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, false)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", sendCodeBody(email))).Want(http.StatusForbidden)
	if n := dbfx.Count(t, `SELECT count(*) FROM verification_code WHERE email = $1`, email); n != 0 {
		t.Fatalf("a code was stored with signup closed: %d", n)
	}
}

// A blocked email domain never gets a code or an account, even with signup open.
func TestSignupBlockedDomainIsRefused(t *testing.T) {
	t.Setenv(planlimit.BlockedDomainsEnv, "blocked-signup.example")
	email := "signup-" + uuid.NewString()[:8] + "@blocked-signup.example"
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, true)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", sendCodeBody(email))).Want(http.StatusForbidden)
	storeLoginCode(t, h, email, "424242")
	testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", map[string]string{"email": email, "code": "424242"})).Want(http.StatusForbidden)
	if n := dbfx.Count(t, `SELECT count(*) FROM "user" WHERE email = $1`, email); n != 0 {
		t.Fatalf("a blocked-domain signup created %d users", n)
	}
}

// An account created outside public signup (admin, invitation, platform) keeps
// the column default, 'approved', and signs in as before.
func TestExistingAccountIsApprovedByDefault(t *testing.T) {
	email := testutil.UniqueEmail("existing-approved")
	loginAccount(t, email, "")
	h := signupHandler(t, true)
	storeLoginCode(t, h, email, "424242")

	testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", map[string]string{"email": email, "code": "424242"})).Want(http.StatusOK)
	if got := approvalStatusOf(t, email); got != "approved" {
		t.Fatalf("approval_status = %q, want approved", got)
	}
}

// A rejected user can still sign in, so it can see the rejected message. The
// workspace gate, not sign-in, keeps it out.
func TestRejectedUserCanSignInToSeeRejection(t *testing.T) {
	email := testutil.UniqueEmail("signup-rejected")
	loginAccount(t, email, "")
	dbfx.Exec(t, `UPDATE "user" SET approval_status = 'rejected' WHERE email = $1`, email)
	h := signupHandler(t, false)
	storeLoginCode(t, h, email, "424242")

	resp := testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", map[string]string{"email": email, "code": "424242"})).Want(http.StatusOK).Map()
	user, _ := resp["user"].(map[string]any)
	if user["approval_status"] != "rejected" {
		t.Fatalf("response approval_status = %v, want rejected", user["approval_status"])
	}
}

// ALLOWED_EMAILS and ALLOWED_EMAIL_DOMAINS, when set, decide who may open an
// account: a listed address or domain may, and nobody else may. A listed address
// may sign up even with ALLOW_SIGNUP=false (an explicit exception list).
func TestSignupAllowlistLimitsNewAccounts(t *testing.T) {
	allowed := "allowlisted-" + uuid.NewString()[:8] + "@allowlist-domain.example"
	other := "not-allowlisted-" + uuid.NewString()[:8] + "@elsewhere.example"
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email IN ($1, $2)`, allowed, other)
	h := signupHandler(t, true)
	h.cfg.AllowedEmailDomains = []string{"allowlist-domain.example"}

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", sendCodeBody(other))).Want(http.StatusForbidden)
	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", sendCodeBody(allowed))).Want(http.StatusOK)
}

func TestSignupAllowlistAddressIsAnExceptionWhenSignupIsClosed(t *testing.T) {
	email := testutil.UniqueEmail("exception")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, false)
	h.cfg.AllowedEmails = []string{email}

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", sendCodeBody(email))).Want(http.StatusOK)
}
