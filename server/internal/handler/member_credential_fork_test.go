package handler

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
)

// credentialTestBody reads the credential fields the tests check.
type credentialTestBody struct {
	ID     string  `json:"id"`
	UserID string  `json:"user_id"`
	Kind   string  `json:"kind"`
	Number *string `json:"number"`
	Issuer *string `json:"issuer"`
	Status string  `json:"status"`
}

type credentialListTestBody struct {
	Credentials []credentialTestBody `json:"credentials"`
}

// credentialTestEnv is a workspace with two plain members. The number, the issuer and the kind are fixtures (P11).
type credentialTestEnv struct {
	member string
	other  string
}

func setupCredentialTest(t *testing.T) credentialTestEnv {
	t.Helper()
	if testHandler == nil {
		t.Skip("database not available")
	}
	prior := testHandler.FeatureFlags
	testHandler.FeatureFlags = regulationFlags(true)
	t.Cleanup(func() { testHandler.FeatureFlags = prior })

	env := credentialTestEnv{
		member: dbfx.User(t, "credential member", testutil.UniqueEmail("credential-member")),
		other:  dbfx.User(t, "credential other", testutil.UniqueEmail("credential-other")),
	}
	dbfx.Member(t, testWorkspaceID, env.member, "member")
	dbfx.Member(t, testWorkspaceID, env.other, "member")
	t.Cleanup(func() {
		testPool.Exec(t.Context(), `DELETE FROM member_credential WHERE workspace_id = $1`, testWorkspaceID)
		testPool.Exec(t.Context(), `DELETE FROM governance_event WHERE workspace_id = $1 AND kind IN ('credential_confirmed', 'credential_revoked')`, testWorkspaceID)
	})
	return env
}

func credentialsPath() string {
	return fmt.Sprintf("/api/workspaces/%s/credentials", testWorkspaceID)
}

func declareCredential(t *testing.T, asUser string, body map[string]any) *testutil.Response {
	t.Helper()
	req := withURLParams(newRequestAs(asUser, http.MethodPost, credentialsPath(), body), "id", testWorkspaceID)
	return testutil.Call(t, testHandler.DeclareCredential, req)
}

func credentialAction(t *testing.T, asUser, credentialID, action string) *testutil.Response {
	t.Helper()
	path := fmt.Sprintf("%s/%s/%s", credentialsPath(), credentialID, action)
	req := withURLParams(newRequestAs(asUser, http.MethodPost, path, nil), "id", testWorkspaceID, "credentialId", credentialID)
	if action == "confirm" {
		return testutil.Call(t, testHandler.ConfirmCredential, req)
	}
	return testutil.Call(t, testHandler.RevokeCredential, req)
}

func listCredentials(t *testing.T, asUser string) []credentialTestBody {
	t.Helper()
	req := withURLParams(newRequestAs(asUser, http.MethodGet, credentialsPath(), nil), "id", testWorkspaceID)
	var out credentialListTestBody
	testutil.Call(t, testHandler.ListCredentials, req).Want(http.StatusOK).JSON(&out)
	return out.Credentials
}

func declaredBody(number string) map[string]any {
	return map[string]any{"kind": "tax_agent", "number": number, "issuer": "TST issuer"}
}

func TestCredentialRoutesAnswer404WhileTheFlagIsOff(t *testing.T) {
	env := setupCredentialTest(t)
	testHandler.FeatureFlags = regulationFlags(false)

	declareCredential(t, env.member, declaredBody("TST-001")).Want(http.StatusNotFound)
	listReq := withURLParams(newRequestAs(env.member, http.MethodGet, credentialsPath(), nil), "id", testWorkspaceID)
	testutil.Call(t, testHandler.ListCredentials, listReq).Want(http.StatusNotFound)
	credentialAction(t, testUserID, "00000000-0000-4000-8000-000000000002", "confirm").Want(http.StatusNotFound)
}

func TestDeclaredCredentialIsPendingAndHiddenFromOtherMembers(t *testing.T) {
	env := setupCredentialTest(t)

	var declared credentialTestBody
	declareCredential(t, env.member, declaredBody("TST-001")).Want(http.StatusCreated).JSON(&declared)
	if declared.Status != "pending" {
		t.Fatalf("a declared credential starts pending, got %q", declared.Status)
	}
	if declared.Number == nil || *declared.Number != "TST-001" {
		t.Fatalf("the holder sees the number of their own credential")
	}

	var seen *credentialTestBody
	rows := listCredentials(t, env.other)
	for i := range rows {
		if rows[i].ID == declared.ID {
			seen = &rows[i]
		}
	}
	if seen == nil {
		t.Fatalf("another member lists the workspace's credentials")
	}
	if seen.Kind != "tax_agent" || seen.Status != "pending" {
		t.Fatalf("another member sees kind and status, got kind %q status %q", seen.Kind, seen.Status)
	}
	if seen.Number != nil || seen.Issuer != nil {
		t.Fatalf("another member must not see the number or the issuer")
	}
}

func TestAgentCannotDeclareCredential(t *testing.T) {
	env := setupCredentialTest(t)
	req := withURLParams(newRequestAs(env.member, http.MethodPost, credentialsPath(), declaredBody("TST-002")), "id", testWorkspaceID)
	req.Header.Set("X-Actor-Source", "task_token")
	testutil.Call(t, testHandler.DeclareCredential, req).Want(http.StatusForbidden)
}

func TestMemberCannotConfirmButOwnerCan(t *testing.T) {
	env := setupCredentialTest(t)
	var declared credentialTestBody
	declareCredential(t, env.member, declaredBody("TST-003")).Want(http.StatusCreated).JSON(&declared)

	if code := credentialAction(t, env.member, declared.ID, "confirm").Want(http.StatusForbidden).Map()["code"]; code != "credential_admin_only" {
		t.Fatalf("a member's confirm refused with code %v, want credential_admin_only", code)
	}

	var confirmed credentialTestBody
	credentialAction(t, testUserID, declared.ID, "confirm").Want(http.StatusOK).JSON(&confirmed)
	if confirmed.Status != "confirmed" {
		t.Fatalf("the owner's confirm gives status %q, want confirmed", confirmed.Status)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'credential_confirmed' AND subject_id = $2`, testWorkspaceID, declared.ID); n != 1 {
		t.Fatalf("confirmation wrote %d governance entries, want 1", n)
	}
}

func TestRevokedCredentialCannotBeConfirmedAgain(t *testing.T) {
	env := setupCredentialTest(t)
	var declared credentialTestBody
	declareCredential(t, env.member, declaredBody("TST-004")).Want(http.StatusCreated).JSON(&declared)

	var revoked credentialTestBody
	credentialAction(t, testUserID, declared.ID, "revoke").Want(http.StatusOK).JSON(&revoked)
	if revoked.Status != "revoked" {
		t.Fatalf("revoke gives status %q, want revoked", revoked.Status)
	}
	if code := credentialAction(t, testUserID, declared.ID, "confirm").Want(http.StatusConflict).Map()["code"]; code != "credential_revoked" {
		t.Fatalf("confirm after revoke gives code %v, want credential_revoked", code)
	}
}

func TestExpiredCredentialShowsExpired(t *testing.T) {
	env := setupCredentialTest(t)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	body := declaredBody("TST-005")
	body["valid_until"] = yesterday
	var declared credentialTestBody
	declareCredential(t, env.member, body).Want(http.StatusCreated).JSON(&declared)
	credentialAction(t, testUserID, declared.ID, "confirm").Want(http.StatusOK)

	for _, row := range listCredentials(t, testUserID) {
		if row.ID == declared.ID && row.Status != "expired" {
			t.Fatalf("a credential past its last day shows %q, want expired", row.Status)
		}
	}
}

func TestDeclareRefusesInvalidFields(t *testing.T) {
	env := setupCredentialTest(t)
	cases := []struct {
		name string
		body map[string]any
		code string
	}{
		{"number over 64 characters", declaredBody(strings.Repeat("n", 65)), "credential_number_invalid"},
		{"unknown kind", map[string]any{"kind": "surgeon", "number": "TST-006"}, "credential_kind_invalid"},
		{"issuer over 200 characters", map[string]any{"kind": "tax_agent", "number": "TST-007", "issuer": strings.Repeat("i", 201)}, "credential_issuer_invalid"},
		{"valid_until not a day", map[string]any{"kind": "tax_agent", "number": "TST-008", "valid_until": "08/12/2026"}, "credential_valid_until_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code := declareCredential(t, env.member, tc.body).Want(http.StatusBadRequest).Map()["code"]; code != tc.code {
				t.Fatalf("code = %v, want %s", code, tc.code)
			}
		})
	}
}

func TestConfirmUnknownCredential(t *testing.T) {
	setupCredentialTest(t)
	if code := credentialAction(t, testUserID, "00000000-0000-4000-8000-0000000000ff", "confirm").Want(http.StatusNotFound).Map()["code"]; code != "credential_not_found" {
		t.Fatalf("code = %v, want credential_not_found", code)
	}
	credentialAction(t, testUserID, "not-a-uuid", "confirm").Want(http.StatusBadRequest)
}
