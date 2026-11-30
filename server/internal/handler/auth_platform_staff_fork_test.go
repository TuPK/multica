package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestGetMeIncludesIsPlatformStaff(t *testing.T) {
	requireTenantDB(t)

	userID := dbfx.User(t, "Platform Staff Check", testutil.UniqueEmail("platform-staff-flag"))

	fetchMe := func() UserResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("X-User-ID", userID)
		var resp UserResponse
		testutil.Call(t, testHandler.GetMe, req).Want(http.StatusOK).JSON(&resp)
		return resp
	}

	if got := fetchMe(); got.IsPlatformStaff {
		t.Fatalf("is_platform_staff: want false for non-staff user, got true")
	}

	dbfx.Exec(t, `INSERT INTO platform_staff (user_id, role) VALUES ($1::uuid, 'admin')`, userID)
	dbfx.Cleanup(t, `DELETE FROM platform_staff WHERE user_id = $1::uuid`, userID)

	if got := fetchMe(); !got.IsPlatformStaff {
		t.Fatalf("is_platform_staff: want true for active platform_staff user, got false")
	}

	dbfx.Exec(t, `UPDATE platform_staff SET revoked_at = now() WHERE user_id = $1::uuid`, userID)

	if got := fetchMe(); got.IsPlatformStaff {
		t.Fatalf("is_platform_staff: want false after platform_staff row is revoked, got true")
	}
}

func TestUpdateMePreservesIsPlatformStaff(t *testing.T) {
	requireTenantDB(t)

	userID := dbfx.User(t, "Platform Staff Update", testutil.UniqueEmail("platform-staff-update"))
	dbfx.Exec(t, `INSERT INTO platform_staff (user_id, role) VALUES ($1::uuid, 'support')`, userID)
	dbfx.Cleanup(t, `DELETE FROM platform_staff WHERE user_id = $1::uuid`, userID)

	body, err := json.Marshal(map[string]string{"name": "Updated Platform Staff"})
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPatch, "/api/me", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", userID)

	var resp UserResponse
	testutil.Call(t, testHandler.UpdateMe, req).Want(http.StatusOK).JSON(&resp)
	if !resp.IsPlatformStaff {
		t.Fatalf("UpdateMe is_platform_staff: want true for active platform_staff user, got false")
	}
}
