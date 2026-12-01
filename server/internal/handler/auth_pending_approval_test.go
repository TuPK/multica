package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/auth"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/golang-jwt/jwt/v5"
)

// pendingUser inserts an account that waits for operator approval, as public
// signup leaves it, and returns its id.
func pendingUser(t *testing.T, email string) string {
	t.Helper()
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	return dbfx.User(t, "Pending Test", email, testutil.Cols{"approval_status": "pending"})
}

func approvalStatusByID(t *testing.T, userID string) string {
	t.Helper()
	var status string
	dbfx.QueryRow(t, `SELECT approval_status FROM "user" WHERE id = $1::uuid`, userID).Scan(&status)
	return status
}

// mintSessionToken signs a session token for userID the way issueJWT did, so a
// test can present a token that a pending account already holds.
func mintSessionToken(t *testing.T, userID, email string, lifetime time.Duration) string {
	t.Helper()
	sid, err := auth.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":              userID,
		"email":            email,
		"sid":              sid,
		"exp":              now.Add(lifetime).Unix(),
		"iat":              now.Unix(),
		auth.AuthTimeClaim: now.Unix(),
		auth.AMRClaim:      []string{auth.AMROTP},
	}).SignedString(auth.JWTSecret())
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// A pending account gets no code for any intent, and the refusal happens
// before a verification row is written.
func TestPendingAccountGetsNoCodeForAnyIntent(t *testing.T) {
	tests := []struct {
		name string
		body func(email string) map[string]string
	}{
		{"explicit login", func(e string) map[string]string { return codeBody(e, "login") }},
		{"missing intent", sendCodeBody},
		{"explicit signup", func(e string) map[string]string { return codeBody(e, "signup") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			email := testutil.UniqueEmail("pending-send")
			pendingUser(t, email)
			resp := testutil.Call(t, signupHandler(t, true).SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", tt.body(email))).Want(http.StatusForbidden).Map()
			if resp["code"] != accountPendingApprovalCode {
				t.Fatalf("code = %v, want %q", resp["code"], accountPendingApprovalCode)
			}
			if n := verificationRowsFor(t, email); n != 0 {
				t.Fatalf("a pending account got %d verification rows", n)
			}
		})
	}
}

// A pending account with a code in hand gets no token, no session and no
// login audit row. An approved account with the same code gets all three, so
// the audit lookup is shown to work.
func TestPendingAccountVerifyIssuesNoSession(t *testing.T) {
	email := testutil.UniqueEmail("pending-verify")
	userID := pendingUser(t, email)
	h := signupHandler(t, false)
	storeLoginCode(t, h, email, "424242")

	req, reqID := auditRequest(t, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(email, "424242", "login")), "pending-")
	rec := testutil.Call(t, h.VerifyCode, req).Want(http.StatusForbidden)
	resp := rec.Map()
	if resp["code"] != accountPendingApprovalCode {
		t.Fatalf("code = %v, want %q", resp["code"], accountPendingApprovalCode)
	}
	if _, ok := resp["token"]; ok {
		t.Fatal("a pending account received a token")
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.AuthCookieName && c.Value != "" {
			t.Fatal("a pending account received an auth cookie")
		}
	}
	if n := len(auditEvents(t, reqID, "auth.login")); n != 0 {
		t.Fatalf("a pending account wrote %d login audit rows", n)
	}
	if got := approvalStatusByID(t, userID); got != "pending" {
		t.Fatalf("approval_status = %q after refused login, want pending", got)
	}

	// Positive control: the same flow for an approved account does write the login row.
	approvedEmail := testutil.UniqueEmail("approved-control")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, approvedEmail)
	approvedID := dbfx.User(t, "Approved Control", approvedEmail)
	storeLoginCode(t, h, approvedEmail, "424242")
	okReq, okID := auditRequest(t, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(approvedEmail, "424242", "login")), "approved-")
	testutil.Call(t, h.VerifyCode, okReq).Want(http.StatusOK)
	if n := len(auditEvents(t, okID, "auth.login")); n != 1 {
		t.Fatalf("approved control wrote %d login audit rows for %s, want 1", n, approvedID)
	}
}

// A session token that a pending account already holds is not renewed, and
// no new CLI token is minted for it. An approved account with the same kind of
// token is renewed, which shows the check is what refuses the pending one.
func TestPendingAccountCannotRenewOrMintTokens(t *testing.T) {
	email := testutil.UniqueEmail("pending-renew")
	userID := pendingUser(t, email)
	// Inside the renewal window: a token with a quarter of its lifetime left.
	held := mintSessionToken(t, userID, email, auth.AuthTokenTTL()/4)

	refresh := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/auth/refresh", nil), "X-User-ID", userID, "Authorization", "Bearer "+held)
	resp := testutil.Call(t, testHandler.RefreshSession, refresh).Want(http.StatusForbidden).Map()
	if resp["code"] != accountPendingApprovalCode {
		t.Fatalf("refresh code = %v, want %q", resp["code"], accountPendingApprovalCode)
	}

	cli := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/cli-token", nil), "X-User-ID", userID, "Authorization", "Bearer "+held)
	cliResp := testutil.Call(t, testHandler.IssueCliToken, cli).Want(http.StatusForbidden).Map()
	if cliResp["code"] != accountPendingApprovalCode {
		t.Fatalf("cli-token code = %v, want %q", cliResp["code"], accountPendingApprovalCode)
	}
	if _, ok := cliResp["token"]; ok {
		t.Fatal("a pending account received a CLI token")
	}

	// Positive control: the same token for an approved account renews.
	approvedEmail := testutil.UniqueEmail("approved-renew")
	approvedID := dbfx.User(t, "Approved Renew", approvedEmail)
	approvedHeld := mintSessionToken(t, approvedID, approvedEmail, auth.AuthTokenTTL()/4)
	ok := testutil.WithHeaders(testutil.JSONRequest(http.MethodPost, "/api/auth/refresh", nil), "X-User-ID", approvedID, "Authorization", "Bearer "+approvedHeld)
	testutil.Call(t, testHandler.RefreshSession, ok).Want(http.StatusOK)
}

// The Google sign-in path maps the pending refusal to the same stable code,
// so its callback can show the waiting message.
func TestGoogleLoginReportsPendingApprovalWithStableCode(t *testing.T) {
	rec := httptest.NewRecorder()
	if !writeGoogleLoginActionableError(rec, ErrAccountPendingApproval) {
		t.Fatal("pending approval must be an actionable Google login error")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	resp := rec.Result()
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != accountPendingApprovalCode {
		t.Fatalf("code = %v, want %q", body["code"], accountPendingApprovalCode)
	}
}
