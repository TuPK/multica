package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

func TestUIModePreference(t *testing.T) {
	requireTenantDB(t)

	userID := dbfx.User(t, "UI Mode", testutil.UniqueEmail("ui-mode"))

	getMe := func() UserResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("X-User-ID", userID)
		var resp UserResponse
		testutil.Call(t, testHandler.GetMe, req).Want(http.StatusOK).JSON(&resp)
		return resp
	}
	patchMe := func(body string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/api/me", bytes.NewBufferString(body))
		req.Header.Set("X-User-ID", userID)
		req.Header.Set("Content-Type", "application/json")
		testutil.Call(t, testHandler.UpdateMe, req).Want(want)
	}

	if got := getMe().UIMode; got != "full" {
		t.Fatalf("ui_mode of a new user = %q, want full", got)
	}

	patchMe(`{"ui_mode":"simple"}`, http.StatusOK)
	if got := getMe().UIMode; got != "simple" {
		t.Fatalf("ui_mode after PATCH simple = %q, want simple", got)
	}

	patchMe(`{"ui_mode":"x"}`, http.StatusBadRequest)
	if got := getMe().UIMode; got != "simple" {
		t.Fatalf("ui_mode after a rejected PATCH = %q, want simple", got)
	}

	patchMe(`{"name":"A"}`, http.StatusOK)
	if got := getMe(); got.UIMode != "simple" || got.Name != "A" {
		t.Fatalf("after PATCH name: ui_mode = %q, name = %q; want simple, A", got.UIMode, got.Name)
	}

	patchMe(`{"ui_mode":"full"}`, http.StatusOK)
	if got := getMe().UIMode; got != "full" {
		t.Fatalf("ui_mode after PATCH full = %q, want full", got)
	}
}
