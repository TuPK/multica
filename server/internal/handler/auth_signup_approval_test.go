package handler

import (
	"context"
	"github.com/TuPK/multica/server/internal/auth"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/planlimit"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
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
		Purpose:   auth.VerificationPurposeLogin,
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

// With signup open, the first verify creates the account pending operator
// approval and issues no session. The response says the account waits for
// approval, so the signup screen shows the waiting message, not a sign-in.
func TestPublicSignupCreatesPendingUserWithoutSession(t *testing.T) {
	email := testutil.UniqueEmail("signup-pending")
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, true)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "signup"))).Want(http.StatusOK)
	storeLoginCode(t, h, email, "424242")
	req, reqID := auditRequest(t, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(email, "424242", "signup")), "signup-pending-")
	rec := testutil.Call(t, h.VerifyCode, req).Want(http.StatusForbidden)
	resp := rec.Map()

	if got := approvalStatusOf(t, email); got != "pending" {
		t.Fatalf("approval_status = %q, want pending", got)
	}
	if resp["code"] != accountPendingApprovalCode {
		t.Fatalf("code = %v, want %q", resp["code"], accountPendingApprovalCode)
	}
	if _, ok := resp["token"]; ok {
		t.Fatal("a new pending signup received a token")
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.AuthCookieName && c.Value != "" {
			t.Fatal("a new pending signup received an auth cookie")
		}
	}
	if n := len(auditEvents(t, reqID, "auth.login")); n != 0 {
		t.Fatalf("a new pending signup wrote %d login audit rows", n)
	}
}

// Signup closed keeps the old refusal: no code is stored and no account is created.
func TestSignupClosedRefusesNewEmail(t *testing.T) {
	email := testutil.UniqueEmail("signup-closed")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, false)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "signup"))).Want(http.StatusForbidden)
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

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "signup"))).Want(http.StatusForbidden)
	storeLoginCode(t, h, email, "424242")
	testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(email, "424242", "signup"))).Want(http.StatusForbidden)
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

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(other, "signup"))).Want(http.StatusForbidden)
	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(allowed, "signup"))).Want(http.StatusOK)
}

func TestSignupAllowlistAddressIsAnExceptionWhenSignupIsClosed(t *testing.T) {
	email := testutil.UniqueEmail("exception")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, false)
	h.cfg.AllowedEmails = []string{email}

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "signup"))).Want(http.StatusOK)
}
