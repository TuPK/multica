package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// codeBody is a send-code request for the given intent.
func codeBody(email, intent string) map[string]string {
	return map[string]string{"email": email, "intent": intent}
}

// verifyBody is a verify-code request for the given intent.
func verifyBody(email, code, intent string) map[string]string {
	return map[string]string{"email": email, "code": code, "intent": intent}
}

// Each test counts rows for its own unique address. The database is shared
// with other packages, so totals would not prove anything.
func verificationRowsFor(t *testing.T, email string) int {
	t.Helper()
	return dbfx.Count(t, `SELECT count(*) FROM verification_code WHERE email = $1`, email)
}

func userRowsFor(t *testing.T, email string) int {
	t.Helper()
	return dbfx.Count(t, `SELECT count(*) FROM "user" WHERE email = $1`, email)
}

// A login for an unregistered address is refused before any code is generated
// or emailed, whatever the signup gate says. This includes the case where
// signup is open, which used to send a code to that address.
func TestLoginRefusesUnregisteredAddressBeforeAnyCode(t *testing.T) {
	tests := []struct {
		name       string
		signupOpen bool
		body       func(email string) map[string]string
	}{
		{"explicit login, signup open", true, func(e string) map[string]string { return codeBody(e, "login") }},
		{"explicit login, signup closed", false, func(e string) map[string]string { return codeBody(e, "login") }},
		{"missing intent, signup open", true, sendCodeBody},
		{"missing intent, signup closed", false, sendCodeBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			email := testutil.UniqueEmail("login-refused")
			dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
			dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)

			resp := testutil.Call(t, signupHandler(t, tt.signupOpen).SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", tt.body(email))).Want(http.StatusForbidden).Map()
			if resp["code"] != accountNotRegisteredCode {
				t.Fatalf("code = %v, want %q", resp["code"], accountNotRegisteredCode)
			}
			if resp["error"] != ErrAccountNotRegistered.Error() {
				t.Fatalf("error = %v, want %q", resp["error"], ErrAccountNotRegistered.Error())
			}
			if n := verificationRowsFor(t, email); n != 0 {
				t.Fatalf("refused login wrote %d verification rows", n)
			}
			if n := userRowsFor(t, email); n != 0 {
				t.Fatalf("refused login created %d users", n)
			}
		})
	}
}

// A signup for an unregistered address, with the signup gate open, stores a
// code and sends it. The account is created only when the code is verified.
func TestSignupIntentSendsCodeForUnregisteredAddress(t *testing.T) {
	email := testutil.UniqueEmail("signup-intent")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)

	testutil.Call(t, signupHandler(t, true).SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "signup"))).Want(http.StatusOK)
	if n := verificationRowsFor(t, email); n != 1 {
		t.Fatalf("verification rows = %d, want 1", n)
	}
	if n := userRowsFor(t, email); n != 0 {
		t.Fatalf("send-code created %d users before verification", n)
	}
}

// A verify with login intent for an unregistered address is refused with the
// same code, and no account is created even though a valid code was presented.
func TestVerifyLoginIntentRefusesUnregisteredAddressWithoutCreatingAccount(t *testing.T) {
	email := testutil.UniqueEmail("verify-login-refused")
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, true)
	storeLoginCode(t, h, email, "424242")

	resp := testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(email, "424242", "login"))).Want(http.StatusForbidden).Map()
	if resp["code"] != accountNotRegisteredCode {
		t.Fatalf("code = %v, want %q", resp["code"], accountNotRegisteredCode)
	}
	if n := userRowsFor(t, email); n != 0 {
		t.Fatalf("login verify created %d users", n)
	}
}

// A verify with no intent is a login, so it refuses the same way.
func TestVerifyMissingIntentRefusesUnregisteredAddress(t *testing.T) {
	email := testutil.UniqueEmail("verify-missing-intent")
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	h := signupHandler(t, true)
	storeLoginCode(t, h, email, "424242")

	resp := testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", map[string]string{"email": email, "code": "424242"})).Want(http.StatusForbidden).Map()
	if resp["code"] != accountNotRegisteredCode {
		t.Fatalf("code = %v, want %q", resp["code"], accountNotRegisteredCode)
	}
	if n := userRowsFor(t, email); n != 0 {
		t.Fatalf("missing-intent verify created %d users", n)
	}
}

// Only the two intents are accepted. An unknown value is refused, not read as
// a login or a signup.
func TestUnknownIntentIsRejected(t *testing.T) {
	email := testutil.UniqueEmail("unknown-intent")
	dbfx.Cleanup(t, `DELETE FROM verification_code WHERE email = $1`, email)
	dbfx.Cleanup(t, `DELETE FROM "user" WHERE email = $1`, email)
	h := signupHandler(t, true)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "signin"))).Want(http.StatusBadRequest)
	testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(email, "424242", "signin"))).Want(http.StatusBadRequest)
	if n := verificationRowsFor(t, email); n != 0 {
		t.Fatalf("unknown intent wrote %d verification rows", n)
	}
	if n := userRowsFor(t, email); n != 0 {
		t.Fatalf("unknown intent created %d users", n)
	}
}

// A rejected account still signs in with login intent, so it can see the
// rejection notice. Only pending accounts are refused.
func TestRejectedAccountStillSignsInWithLoginIntent(t *testing.T) {
	email := testutil.UniqueEmail("login-rejected")
	loginAccount(t, email, "")
	dbfx.Exec(t, `UPDATE "user" SET approval_status = 'rejected' WHERE email = $1`, email)
	h := signupHandler(t, false)

	testutil.Call(t, h.SendCode, testutil.JSONRequest(http.MethodPost, "/auth/send-code", codeBody(email, "login"))).Want(http.StatusOK)
	storeLoginCode(t, h, email, "424242")
	resp := testutil.Call(t, h.VerifyCode, testutil.JSONRequest(http.MethodPost, "/auth/verify-code", verifyBody(email, "424242", "login"))).Want(http.StatusOK).Map()

	user, _ := resp["user"].(map[string]any)
	if user["approval_status"] != "rejected" {
		t.Fatalf("response approval_status = %v, want rejected", user["approval_status"])
	}
	if token, _ := resp["token"].(string); token == "" {
		t.Fatal("a rejected account must still receive a session token for the rejection notice")
	}
}
