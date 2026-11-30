package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetConfigReportsPlatformConsoleURL(t *testing.T) {
	fetch := func(host string) AppConfig {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		if host != "" {
			req.Host = host
		}
		w := httptest.NewRecorder()
		testHandler.GetConfig(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GetConfig: expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var cfg AppConfig
		if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
			t.Fatalf("decode config: %v", err)
		}
		return cfg
	}

	t.Setenv("PLATFORM_CONSOLE_ORIGIN", "")
	if got := fetch("app.delegora.io.vn").PlatformConsoleURL; got != "" {
		t.Fatalf("unset PLATFORM_CONSOLE_ORIGIN: want empty, got %q", got)
	}

	t.Setenv("PLATFORM_CONSOLE_ORIGIN", "https://platform.delegora.io.vn/")
	if got := fetch("app.delegora.io.vn").PlatformConsoleURL; got != "https://platform.delegora.io.vn" {
		t.Fatalf("single production origin: want https://platform.delegora.io.vn, got %q", got)
	}

	t.Setenv("PLATFORM_CONSOLE_ORIGIN", "javascript:alert(1), https://platform.delegora.io.vn/login, http://localhost:30001, http://10.70.39.196:30001")
	if got := fetch("10.70.39.196:8080").PlatformConsoleURL; got != "http://10.70.39.196:30001" {
		t.Fatalf("matching host selection: want http://10.70.39.196:30001, got %q", got)
	}
	if got := fetch("localhost:8080").PlatformConsoleURL; got != "http://localhost:30001" {
		t.Fatalf("localhost selection: want http://localhost:30001, got %q", got)
	}
	if got := fetch("app.delegora.io.vn").PlatformConsoleURL; got != "http://localhost:30001" {
		t.Fatalf("fallback to first valid origin: want http://localhost:30001, got %q", got)
	}
}
