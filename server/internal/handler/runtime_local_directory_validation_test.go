package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// runFakeLocalDirectoryDaemon plays the daemon side of a folder check. It sends
// heartbeats through the real DaemonHeartbeat handler until one carries
// pending_local_directory_validation, then reports the body that report
// returns. The returned channel yields the path the daemon was asked to check,
// or "" if the request was never claimed.
func runFakeLocalDirectoryDaemon(t *testing.T, h Handler, runtimeID string, report map[string]any) <-chan string {
	t.Helper()
	pathCh := make(chan string, 1)
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			w := httptest.NewRecorder()
			h.DaemonHeartbeat(w, newOwnerDaemonRequest(http.MethodPost, "/api/daemon/heartbeat", map[string]any{
				"runtime_id": runtimeID,
			}))
			var body struct {
				Pending *struct {
					ID   string `json:"id"`
					Path string `json:"path"`
				} `json:"pending_local_directory_validation"`
			}
			_ = json.NewDecoder(w.Body).Decode(&body)
			if body.Pending != nil {
				pathCh <- body.Pending.Path
				rw := httptest.NewRecorder()
				h.ReportLocalDirectoryValidationResult(rw, withURLParams(
					newOwnerDaemonRequest(http.MethodPost, "/api/daemon/runtimes/"+runtimeID+"/local-directory/validate/"+body.Pending.ID+"/result", report),
					"runtimeId", runtimeID,
					"requestId", body.Pending.ID,
				))
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		pathCh <- ""
	}()
	return pathCh
}

func postValidateLocalDirectory(t *testing.T, h Handler, runtimeID, userID string, body any) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req := withURLParams(
		newRequestAsUser(userID, http.MethodPost, "/api/runtimes/"+runtimeID+"/validate-local-directory", body),
		"runtimeId", runtimeID,
	)
	h.ValidateRuntimeLocalDirectory(w, req)
	return w
}

func countQueuedLocalDirectoryValidations(t *testing.T, runtimeID string) bool {
	t.Helper()
	has, err := testHandler.LocalDirectoryValidationStore.HasPending(context.Background(), runtimeID)
	if err != nil {
		t.Fatalf("HasPending: %v", err)
	}
	return has
}

// TestValidateRuntimeLocalDirectory_ReturnsDaemonReason covers every reason the
// daemon can report, and the success case, through the real heartbeat.
func TestValidateRuntimeLocalDirectory_ReturnsDaemonReason(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	cases := []struct {
		name       string
		report     map[string]any
		wantOK     bool
		wantReason string
	}{
		{"ok", map[string]any{"status": "completed", "ok": true}, true, ""},
		{"not_found", map[string]any{"status": "completed", "ok": false, "reason": "not_found"}, false, "not_found"},
		{"not_a_directory", map[string]any{"status": "completed", "ok": false, "reason": "not_a_directory"}, false, "not_a_directory"},
		{"not_readable", map[string]any{"status": "completed", "ok": false, "reason": "not_readable"}, false, "not_readable"},
		{"not_writable", map[string]any{"status": "completed", "ok": false, "reason": "not_writable"}, false, "not_writable"},
		{"error", map[string]any{"status": "completed", "ok": false, "reason": "error"}, false, "error"},
		{"unsupported", map[string]any{"status": "completed", "ok": false, "reason": "unsupported"}, false, "unsupported"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
			h := *testHandler
			pathCh := runFakeLocalDirectoryDaemon(t, h, runtimeID, tc.report)

			w := postValidateLocalDirectory(t, h, runtimeID, testUserID, map[string]any{"path": "/work/repo"})
			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
			}
			var got LocalDirectoryValidationResponse
			if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if got.OK != tc.wantOK || got.Reason != tc.wantReason {
				t.Fatalf("got ok=%v reason=%q, want ok=%v reason=%q", got.OK, got.Reason, tc.wantOK, tc.wantReason)
			}
			if path := <-pathCh; path != "/work/repo" {
				t.Fatalf("daemon was asked to check %q, want /work/repo", path)
			}
		})
	}
}

// TestValidateRuntimeLocalDirectory_RejectsMalformedPath checks the server-side
// path rules before anything is queued for the daemon.
func TestValidateRuntimeLocalDirectory_RejectsMalformedPath(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	cases := map[string]string{
		"empty":        "   ",
		"relative":     "relative/repo",
		"dot relative": "./repo",
		"contains NUL": "/tmp/a\x00b",
		"too long":     "/" + strings.Repeat("a", localDirectoryValidationMaxPathLength),
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
			w := postValidateLocalDirectory(t, *testHandler, runtimeID, testUserID, map[string]any{"path": path})
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
			if countQueuedLocalDirectoryValidations(t, runtimeID) {
				t.Fatal("a malformed path must not be queued for the daemon")
			}
		})
	}
}

func TestValidateRuntimeLocalDirectory_OfflineRuntimeIsRejected(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
	if _, err := testPool.Exec(context.Background(), `UPDATE agent_runtime SET status = 'offline' WHERE id = $1`, runtimeID); err != nil {
		t.Fatalf("mark runtime offline: %v", err)
	}

	w := postValidateLocalDirectory(t, *testHandler, runtimeID, testUserID, map[string]any{"path": "/work/repo"})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
	if countQueuedLocalDirectoryValidations(t, runtimeID) {
		t.Fatal("an offline runtime must not get a queued check")
	}
}

func TestValidateRuntimeLocalDirectory_UnknownRuntimeIsNotFound(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	w := postValidateLocalDirectory(t, *testHandler, uuid.NewString(), testUserID, map[string]any{"path": "/work/repo"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

// TestValidateRuntimeLocalDirectory_OwnerOnly keeps the check to the runtime's
// owner. A non-owner must not learn whether a path exists on someone else's
// machine, even when the runtime is public.
func TestValidateRuntimeLocalDirectory_OwnerOnly(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
	memberID := createRuntimeLocalSkillTestMember(t, "member")
	if _, err := testPool.Exec(context.Background(), `UPDATE agent_runtime SET visibility = 'public' WHERE id = $1`, runtimeID); err != nil {
		t.Fatalf("make runtime public: %v", err)
	}

	w := postValidateLocalDirectory(t, *testHandler, runtimeID, memberID, map[string]any{"path": "/work/repo"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for a non-owner, got %d: %s", w.Code, w.Body.String())
	}
	if countQueuedLocalDirectoryValidations(t, runtimeID) {
		t.Fatal("a non-owner must not queue a check")
	}
}

// TestValidateRuntimeLocalDirectory_NoDaemonReportTimesOut covers a runtime
// that looks online but never claims the check, such as a daemon too old to
// know the request kind.
func TestValidateRuntimeLocalDirectory_NoDaemonReportTimesOut(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	prev := localDirectoryValidationTimeout
	localDirectoryValidationTimeout = 200 * time.Millisecond
	t.Cleanup(func() { localDirectoryValidationTimeout = prev })

	runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
	w := postValidateLocalDirectory(t, *testHandler, runtimeID, testUserID, map[string]any{"path": "/work/repo"})
	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "did not check the folder in time") {
		t.Fatalf("timeout response should name the cause, got %s", w.Body.String())
	}
}

func TestValidateRuntimeLocalDirectory_DaemonFailureIsBadGateway(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
	h := *testHandler
	pathCh := runFakeLocalDirectoryDaemon(t, h, runtimeID, map[string]any{"status": "failed", "error": "boom"})

	w := postValidateLocalDirectory(t, h, runtimeID, testUserID, map[string]any{"path": "/work/repo"})
	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", w.Code, w.Body.String())
	}
	<-pathCh
}

func TestReportLocalDirectoryValidationResult_RejectsUnknownReason(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
	req, err := testHandler.LocalDirectoryValidationStore.Create(context.Background(), runtimeID, "/work/repo")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	w := httptest.NewRecorder()
	testHandler.ReportLocalDirectoryValidationResult(w, withURLParams(
		newOwnerDaemonRequest(http.MethodPost, "/api/daemon/runtimes/"+runtimeID+"/local-directory/validate/"+req.ID+"/result", map[string]any{
			"status": "completed", "ok": false, "reason": "made_up",
		}),
		"runtimeId", runtimeID,
		"requestId", req.ID,
	))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	got, err := testHandler.LocalDirectoryValidationStore.Get(context.Background(), req.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %v, %v", got, err)
	}
	if got.Status != LocalDirectoryValidationPending {
		t.Fatalf("a rejected report must leave the check unfinished, got %s", got.Status)
	}
}

func TestReportLocalDirectoryValidationResult_IgnoresStaleReport(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
	ctx := context.Background()
	req, err := testHandler.LocalDirectoryValidationStore.Create(ctx, runtimeID, "/work/repo")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := testHandler.LocalDirectoryValidationStore.Complete(ctx, req.ID, false, "not_found"); err != nil {
		t.Fatalf("complete: %v", err)
	}

	w := httptest.NewRecorder()
	testHandler.ReportLocalDirectoryValidationResult(w, withURLParams(
		newOwnerDaemonRequest(http.MethodPost, "/api/daemon/runtimes/"+runtimeID+"/local-directory/validate/"+req.ID+"/result", map[string]any{
			"status": "completed", "ok": true,
		}),
		"runtimeId", runtimeID,
		"requestId", req.ID,
	))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for a stale report, got %d: %s", w.Code, w.Body.String())
	}
	got, err := testHandler.LocalDirectoryValidationStore.Get(ctx, req.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %v, %v", got, err)
	}
	if got.OK || got.Reason != "not_found" {
		t.Fatalf("a stale report must not overwrite the result: ok=%v reason=%q", got.OK, got.Reason)
	}
}

func TestReportLocalDirectoryValidationResult_RejectsOtherRuntime(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeA := createRuntimeLocalSkillTestRuntime(t, testUserID)
	runtimeB := createRuntimeLocalSkillTestRuntime(t, testUserID)
	req, err := testHandler.LocalDirectoryValidationStore.Create(context.Background(), runtimeA, "/work/repo")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	w := httptest.NewRecorder()
	testHandler.ReportLocalDirectoryValidationResult(w, withURLParams(
		newOwnerDaemonRequest(http.MethodPost, "/api/daemon/runtimes/"+runtimeB+"/local-directory/validate/"+req.ID+"/result", map[string]any{
			"status": "completed", "ok": true,
		}),
		"runtimeId", runtimeB,
		"requestId", req.ID,
	))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for a report from another runtime, got %d: %s", w.Code, w.Body.String())
	}
}

func TestValidateLocalDirectoryValidationPath(t *testing.T) {
	cases := []struct {
		path    string
		wantMsg string
	}{
		{"/home/me/repo", ""},
		{`C:\Users\me\repo`, ""},
		{`\\server\share\repo`, ""},
		{"", "path is required"},
		{"repo", "path must be absolute"},
		{"/tmp/a\x00b", "path must not contain NUL characters"},
		{"/" + strings.Repeat("a", localDirectoryValidationMaxPathLength), "path is too long"},
	}
	for _, tc := range cases {
		if got := validateLocalDirectoryValidationPath(tc.path); got != tc.wantMsg {
			t.Errorf("validateLocalDirectoryValidationPath(%q) = %q, want %q", tc.path, got, tc.wantMsg)
		}
	}
}

func TestInMemoryLocalDirectoryValidationStore_ClaimsOldestAndTimesOut(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryLocalDirectoryValidationStore()
	first, err := store.Create(ctx, "rt-v", "/first")
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	if _, err := store.Create(ctx, "rt-v", "/second"); err != nil {
		t.Fatalf("create second: %v", err)
	}

	claimed, err := store.PopPending(ctx, "rt-v")
	if err != nil || claimed == nil {
		t.Fatalf("pop: %v, %v", claimed, err)
	}
	if claimed.ID != first.ID || claimed.Path != "/first" {
		t.Fatalf("claimed %s %q, want the oldest request", claimed.ID, claimed.Path)
	}
	if claimed.Status != LocalDirectoryValidationRunning {
		t.Fatalf("claimed status = %s, want running", claimed.Status)
	}

	// Age the claimed record past the timeout without a report. Get must
	// report a terminal timeout so the handler stops waiting.
	aged := time.Now().Add(-(localDirectoryValidationTimeout + time.Second))
	store.requests[first.ID].RunStartedAt = &aged
	got, err := store.Get(ctx, first.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %v, %v", got, err)
	}
	if got.Status != LocalDirectoryValidationTimeout {
		t.Fatalf("status = %s, want timeout", got.Status)
	}
}

func TestRedisLocalDirectoryValidationStore_Lifecycle(t *testing.T) {
	rdb := newRedisTestClient(t)
	ctx := context.Background()
	// Two store values over one Redis client stand in for two API nodes.
	nodeA := NewRedisLocalDirectoryValidationStore(rdb)
	nodeB := NewRedisLocalDirectoryValidationStore(rdb)

	req, err := nodeA.Create(ctx, "rt-redis", "/work/repo")
	if err != nil {
		t.Fatalf("create on node A: %v", err)
	}
	if has, err := nodeB.HasPending(ctx, "rt-redis"); err != nil || !has {
		t.Fatalf("node B should see the pending check: has=%v err=%v", has, err)
	}
	claimed, err := nodeB.PopPending(ctx, "rt-redis")
	if err != nil || claimed == nil || claimed.ID != req.ID || claimed.Path != "/work/repo" {
		t.Fatalf("node B pop: %+v, %v", claimed, err)
	}
	if err := nodeB.Complete(ctx, req.ID, false, "not_writable"); err != nil {
		t.Fatalf("complete on node B: %v", err)
	}
	got, err := nodeA.Get(ctx, req.ID)
	if err != nil || got == nil {
		t.Fatalf("node A get: %v, %v", got, err)
	}
	if got.Status != LocalDirectoryValidationCompleted || got.OK || got.Reason != "not_writable" {
		t.Fatalf("node A sees %+v, want completed not_writable", got)
	}
}
