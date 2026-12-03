package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/testutil"
)

// zaloInstalled installs a bot against the fake API and returns the installation.
func zaloInstalled(t *testing.T, h *Handler, name string) ZaloInstallationResponse {
	t.Helper()
	agentID := createHandlerTestAgent(t, name, []byte("[]"))
	cleanupZaloRows(t, testWorkspaceID)
	var created ZaloInstallationResponse
	testutil.Call(t, h.RegisterZaloBot, zaloRequest(http.MethodPost, zaloInstallPath(agentID), testUserID, testWorkspaceID, map[string]string{"bot_token": zaloTestToken})).Want(http.StatusOK).JSON(&created)
	return created
}

// zaloLink links userID to the installation as a chat user.
func zaloLink(t *testing.T, h *Handler, inst ZaloInstallationResponse, userID string) {
	t.Helper()
	tok, err := h.Zalo.Bindings.Mint(context.Background(), parseUUID(testWorkspaceID), parseUUID(inst.ID), "zalo-user-"+uuid.NewString()[:8])
	if err != nil {
		t.Fatal(err)
	}
	req := newRequest(http.MethodPost, "/api/zalo/binding/redeem", map[string]string{"token": tok.Raw})
	req.Header.Set("X-User-ID", userID)
	testutil.Call(t, h.RedeemZaloBindingToken, req).Want(http.StatusOK)
}

func cleanupJobNotice(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM job_notice_preference WHERE workspace_id = $1::uuid`, testWorkspaceID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM job_notice_delivery WHERE workspace_id = $1::uuid`, testWorkspaceID)
	})
}

func TestJobNoticePreferenceNeedsALinkedMember(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)
	cleanupJobNotice(t)
	inst := zaloInstalled(t, h, "Notice Pref Agent")
	path := "/api/workspaces/x/zalo/job-notice-preference"
	put := func(user, ws string, body any) *testutil.Response {
		return testutil.Call(t, h.PutJobNoticePreference, zaloRequest(http.MethodPut, path, user, ws, body))
	}
	get := func() (out JobNoticePreferenceResponse) {
		testutil.Call(t, h.GetJobNoticePreference, zaloRequest(http.MethodGet, path, testUserID, testWorkspaceID, nil)).Want(http.StatusOK).JSON(&out)
		return out
	}
	both := map[string]bool{"enabled": false, "include_summary": false}

	// Not linked: refused, and a read shows the defaults.
	put(testUserID, testWorkspaceID, both).Want(http.StatusForbidden)
	if got := get(); !got.Enabled || !got.IncludeSummary || got.Linked {
		t.Fatalf("before link = %+v", got)
	}

	// Not a member of the workspace: refused.
	outsider := dbfx.User(t, "Notice Outsider", testutil.UniqueEmail("notice-outsider"))
	put(outsider, testWorkspaceID, both).WantOneOf(http.StatusForbidden, http.StatusNotFound)

	zaloLink(t, h, inst, testUserID)

	// Malformed bodies are 400 with a code, and change nothing.
	for name, body := range map[string]any{
		"missing field": map[string]bool{"enabled": false},
		"wrong type":    map[string]string{"enabled": "no", "include_summary": "no"},
		"not an object": []int{1},
	} {
		var out map[string]string
		put(testUserID, testWorkspaceID, body).Want(http.StatusBadRequest).JSON(&out)
		if out["code"] != "invalid_job_notice_preference" {
			t.Fatalf("%s: body = %v", name, out)
		}
	}
	if got := get(); !got.Enabled || !got.IncludeSummary || !got.Linked {
		t.Fatalf("after bad bodies = %+v", got)
	}

	put(testUserID, testWorkspaceID, map[string]bool{"enabled": true, "include_summary": false}).Want(http.StatusOK)
	if got := get(); !got.Enabled || got.IncludeSummary {
		t.Fatalf("after put = %+v", got)
	}
	put(testUserID, testWorkspaceID, both).Want(http.StatusOK)
	if got := get(); got.Enabled || got.IncludeSummary {
		t.Fatalf("after second put = %+v", got)
	}
	var rows int
	dbfx.QueryRow(t, `SELECT count(*) FROM job_notice_preference WHERE workspace_id = $1::uuid AND user_id = $2::uuid`, testWorkspaceID, testUserID).Scan(&rows)
	if rows != 1 {
		t.Fatalf("preference rows = %d, want 1", rows)
	}
}

func TestJobNoticePreferenceIs404WhileTheFlagIsOff(t *testing.T) {
	h := zaloHandler(t, false, newZaloFakeAPI(t))
	path := "/api/workspaces/x/zalo/job-notice-preference"
	testutil.Call(t, h.GetJobNoticePreference, zaloRequest(http.MethodGet, path, testUserID, testWorkspaceID, nil)).Want(http.StatusNotFound)
	testutil.Call(t, h.PutJobNoticePreference, zaloRequest(http.MethodPut, path, testUserID, testWorkspaceID, map[string]bool{"enabled": true, "include_summary": true})).Want(http.StatusNotFound)
}

func TestZaloInstallationsShowTheLastNoticeFailureWithoutTheToken(t *testing.T) {
	api := newZaloFakeAPI(t)
	h := zaloHandler(t, true, api)
	cleanupJobNotice(t)
	inst := zaloInstalled(t, h, "Notice State Agent")
	list := func() ZaloInstallationResponse {
		var out struct {
			Installations []ZaloInstallationResponse `json:"installations"`
		}
		testutil.Call(t, h.ListZaloInstallations, zaloRequest(http.MethodGet, "/api/workspaces/x/zalo/installations", testUserID, testWorkspaceID, nil)).Want(http.StatusOK).JSON(&out)
		if len(out.Installations) != 1 {
			t.Fatalf("installations = %+v", out.Installations)
		}
		return out.Installations[0]
	}
	if got := list(); got.DeliveryState != "ok" || got.LastDeliveryError != "" {
		t.Fatalf("no notices: %+v", got)
	}

	insert := func(state, lastErr, createdAt string, ref int) {
		t.Helper()
		_, err := testPool.Exec(context.Background(), `
			INSERT INTO job_notice_delivery (workspace_id, issue_id, user_id, installation_id, milestone, ref_number, state, attempts, last_error, expires_at, created_at)
			VALUES ($1::uuid, gen_random_uuid(), $2::uuid, $3::uuid, 'done', $4, $5, 1, $6, now() + interval '1 day', $7::timestamptz)`,
			testWorkspaceID, testUserID, inst.ID, ref, state, lastErr, createdAt)
		if err != nil {
			t.Fatal(err)
		}
	}
	insert("failed", "zalo: sendMessage 401 for bot"+zaloTestToken+" Unauthorized", "2030-01-01T00:00:00Z", 1)
	got := list()
	if got.DeliveryState != "error" || got.LastDeliveryError == "" {
		t.Fatalf("with a failure: %+v", got)
	}
	if want := zaloTestToken; strings.Contains(got.LastDeliveryError, want) || strings.Contains(got.LastDeliveryError, "fake-zalo-secret") {
		t.Fatalf("token leaked: %q", got.LastDeliveryError)
	}

	// A later notice that went through puts the channel back to ok.
	insert("sent", "", "2030-01-02T00:00:00Z", 2)
	if got := list(); got.DeliveryState != "ok" || got.LastDeliveryError != "" {
		t.Fatalf("after a sent notice: %+v", got)
	}
}
