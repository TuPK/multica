package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/cli"
)

// devicePollServer answers the device poll: pending for the first pendingCalls
// requests, then the given status and body.
func devicePollServer(t *testing.T, pendingCalls int32, finalStatus int, finalBody any) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/cli/device/token" {
			http.NotFound(w, r)
			return
		}
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n <= pendingCalls {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
			return
		}
		w.WriteHeader(finalStatus)
		_ = json.NewEncoder(w).Encode(finalBody)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestPollCLIDeviceTokenWaitsThenReturnsToken(t *testing.T) {
	srv, calls := devicePollServer(t, 2, http.StatusOK, map[string]string{"token": "mul_issued"})
	client := cli.NewAPIClient(srv.URL, "", "")

	token, err := pollCLIDeviceToken(context.Background(), client, "device-code", time.Millisecond, time.Minute)
	if err != nil {
		t.Fatalf("pollCLIDeviceToken: %v", err)
	}
	if token != "mul_issued" {
		t.Fatalf("token = %q, want mul_issued", token)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("poll calls = %d, want 3 (two pending, one approved)", got)
	}
}

func TestPollCLIDeviceTokenStopsOnExpiredCode(t *testing.T) {
	srv, _ := devicePollServer(t, 0, http.StatusBadRequest, map[string]string{"error": "expired_token"})
	client := cli.NewAPIClient(srv.URL, "", "")

	_, err := pollCLIDeviceToken(context.Background(), client, "device-code", time.Millisecond, time.Minute)
	if err == nil {
		t.Fatal("expected an error for an expired code")
	}
}

func TestPollCLIDeviceTokenGivesUpAtDeadline(t *testing.T) {
	srv, _ := devicePollServer(t, 1<<30, http.StatusOK, nil)
	client := cli.NewAPIClient(srv.URL, "", "")

	_, err := pollCLIDeviceToken(context.Background(), client, "device-code", time.Millisecond, 20*time.Millisecond)
	if err == nil {
		t.Fatal("expected an error once the code's lifetime has passed")
	}
}
