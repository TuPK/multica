package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/auth"
	"github.com/TuPK/multica/server/internal/middleware"
)

// nodeTokenCall sends one request carrying a managed-node (mcn_) token, bound
// to testWorkspaceID and owned by testUserID, through the real DaemonAuth
// middleware into handle.
func nodeTokenCall(t *testing.T, handle http.HandlerFunc, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	fleet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"valid": true, "owner_id": testUserID, "workspace_id": testWorkspaceID,
			"instance_id": "i-test", "instance_record_id": "r-test",
		})
	}))
	t.Cleanup(fleet.Close)
	verifier := auth.NewCloudPATVerifier(auth.CloudPATVerifierConfig{FleetBaseURL: fleet.URL})

	var payload *strings.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		payload = strings.NewReader(string(raw))
	} else {
		payload = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, payload)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer mcn_handler_test")
	rec := httptest.NewRecorder()
	middleware.DaemonAuth(testHandler.Queries, nil, nil, verifier, nil)(handle).ServeHTTP(rec, req)
	return rec
}

// A node token reaches the daemon handlers through requireDaemonWorkspaceAccess
// unchanged: it registers a runtime in its workspace, owns it, heartbeats it,
// lists only its own workspace, and cannot name another one.
func TestDaemonRoutes_NodeToken(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}

	list := nodeTokenCall(t, testHandler.ListDaemonWorkspaces, "GET", "/api/daemon/workspaces", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list workspaces: %d %s", list.Code, list.Body.String())
	}
	var workspaces []DaemonWorkspaceResponse
	if err := json.Unmarshal(list.Body.Bytes(), &workspaces); err != nil {
		t.Fatal(err)
	}
	if len(workspaces) != 1 || workspaces[0].ID != testWorkspaceID {
		t.Fatalf("node token listed %+v, want only %s", workspaces, testWorkspaceID)
	}

	reg := nodeTokenCall(t, testHandler.DaemonRegister, "POST", "/api/daemon/register", map[string]any{
		"workspace_id": testWorkspaceID,
		"daemon_id":    "test-daemon-mcn",
		"device_name":  "test-device",
		"runtimes":     []map[string]any{{"name": "test-runtime", "type": "claude", "version": "1.0.0", "status": "online"}},
	})
	if reg.Code != http.StatusOK {
		t.Fatalf("register: %d %s", reg.Code, reg.Body.String())
	}
	var regResp struct {
		Runtimes []struct {
			ID string `json:"id"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(reg.Body.Bytes(), &regResp); err != nil || len(regResp.Runtimes) == 0 {
		t.Fatalf("register response: %v %s", err, reg.Body.String())
	}
	runtimeID := regResp.Runtimes[0].ID
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM agent_runtime WHERE id = $1`, runtimeID)
	})

	hb := nodeTokenCall(t, testHandler.DaemonHeartbeat, "POST", "/api/daemon/heartbeat", map[string]any{"runtime_id": runtimeID})
	if hb.Code != http.StatusOK {
		t.Fatalf("heartbeat on the node's own runtime: %d %s", hb.Code, hb.Body.String())
	}

	other := nodeTokenCall(t, testHandler.DaemonRegister, "POST", "/api/daemon/register", map[string]any{
		"workspace_id": "00000000-0000-0000-0000-000000000000",
		"daemon_id":    "test-daemon-mcn",
		"device_name":  "test-device",
		"runtimes":     []map[string]any{{"name": "test-runtime", "type": "claude", "version": "1.0.0", "status": "online"}},
	})
	if other.Code != http.StatusForbidden {
		t.Fatalf("register in another workspace: %d, want 403", other.Code)
	}
}
