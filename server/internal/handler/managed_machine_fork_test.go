package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/cloudruntime"
	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/entitlement/entitlementtest"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// fakeFleet stands in for the Fleet service behind DELEGORA_CLOUD_URL. Like the
// real one it keeps one node per workspace: a second create returns the node
// that exists.
type fakeFleet struct {
	mu      sync.Mutex
	nodes   map[string]string // workspace id -> node status
	posts   int               // create requests received
	creates int               // nodes actually made
	last    cloudruntime.Request

	// status is the status a new node gets (default launching).
	status string
	// reply, when set, answers every request instead of the node logic.
	reply *cloudruntime.Response
	err   error
}

func newFakeFleet() *fakeFleet {
	return &fakeFleet{nodes: map[string]string{}, status: "launching"}
}

func (f *fakeFleet) Enabled() bool { return true }

func (f *fakeFleet) Do(_ context.Context, req cloudruntime.Request) (*cloudruntime.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts++
	f.last = req
	if f.err != nil {
		return nil, f.err
	}
	if f.reply != nil {
		return f.reply, nil
	}
	var body struct {
		WorkspaceID string `json:"workspace_id"`
	}
	_ = json.Unmarshal(req.Body, &body)
	code := http.StatusOK
	if _, ok := f.nodes[body.WorkspaceID]; !ok {
		f.nodes[body.WorkspaceID] = f.status
		f.creates++
		code = http.StatusCreated
	}
	out, _ := json.Marshal(map[string]any{"id": "node-" + body.WorkspaceID, "status": f.nodes[body.WorkspaceID]})
	return &cloudruntime.Response{StatusCode: code, Header: http.Header{}, Body: out}, nil
}

func fleetReply(status int, body string) *cloudruntime.Response {
	return &cloudruntime.Response{StatusCode: status, Header: http.Header{}, Body: []byte(body)}
}

func managedMachineEntitlement(entitled bool) *entitlementtest.Stub {
	stub := entitlementtest.New()
	gate := entitlement.Gate{Action: entitlement.ActionOff}
	if !entitled {
		zero := 0
		gate = entitlement.Gate{Action: entitlement.ActionEnforce, Limit: &zero}
	}
	stub.Set(uuid.MustParse(testWorkspaceID), entitlement.GateManagedMachine, entitlement.Decision{Gate: gate})
	return stub
}

// managedMachineHandler is the shared test handler with the managed_machine
// flag, the plan entitlement and the Fleet client set.
func managedMachineHandler(flagOn, entitled bool, fleet cloudRuntimeProxy) *Handler {
	h := *testHandler
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.ManagedMachine, featureflag.Rule{Default: flagOn})
	h.FeatureFlags = featureflag.NewService(p)
	h.Entitlements = managedMachineEntitlement(entitled)
	h.CloudRuntime = fleet
	return &h
}

type ensureResult struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func callEnsure(t *testing.T, h *Handler) (int, ensureResult, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.EnsureManagedMachine(w, newRequest("POST", "/api/managed-machine/ensure", nil))
	var out ensureResult
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Body.String()
}

func TestManagedMachineEnsureFlagOffIs404(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	fleet := newFakeFleet()
	code, _, body := callEnsure(t, managedMachineHandler(false, true, fleet))
	if code != http.StatusNotFound {
		t.Fatalf("flag off: %d %s, want 404", code, body)
	}
	if fleet.posts != 0 {
		t.Fatalf("flag off: the Fleet was called %d times, want 0", fleet.posts)
	}
}

// The flag defaults to off: a handler with no rule for it answers 404.
func TestManagedMachineEnsureFlagDefaultsOff(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	fleet := newFakeFleet()
	h := managedMachineHandler(true, true, fleet)
	h.FeatureFlags = featureflag.NewService(featureflag.NewStaticProvider())
	if code, _, body := callEnsure(t, h); code != http.StatusNotFound {
		t.Fatalf("no rule for the flag: %d %s, want 404", code, body)
	}
	if fleet.posts != 0 {
		t.Fatalf("the Fleet was called %d times, want 0", fleet.posts)
	}
}

func TestManagedMachineEnsureNoEntitlementIsUnavailable(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	fleet := newFakeFleet()
	code, got, body := callEnsure(t, managedMachineHandler(true, false, fleet))
	if code != http.StatusOK || got.Status != "unavailable" {
		t.Fatalf("no entitlement: %d %s, want 200 unavailable", code, body)
	}
	if fleet.posts != 0 {
		t.Fatalf("no entitlement: the Fleet was called %d times, want 0", fleet.posts)
	}

	// No entitlement source at all (a self-hosted install) is the same answer.
	h := managedMachineHandler(true, true, fleet)
	h.Entitlements = nil
	if code, got, body := callEnsure(t, h); code != http.StatusOK || got.Status != "unavailable" {
		t.Fatalf("nil entitlements: %d %s, want 200 unavailable", code, body)
	}
	if fleet.posts != 0 {
		t.Fatalf("nil entitlements: the Fleet was called %d times, want 0", fleet.posts)
	}
}

func TestManagedMachineEnsureCallsFleetOncePerRequest(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	fleet := newFakeFleet()
	h := managedMachineHandler(true, true, fleet)

	code, got, body := callEnsure(t, h)
	if code != http.StatusOK || got.Status != "preparing" {
		t.Fatalf("first call: %d %s, want 200 preparing", code, body)
	}
	if fleet.posts != 1 || fleet.creates != 1 {
		t.Fatalf("first call: %d Fleet requests and %d nodes, want 1 and 1", fleet.posts, fleet.creates)
	}
	if fleet.last.Method != http.MethodPost || fleet.last.Path != "/api/v1/nodes" {
		t.Errorf("Fleet request = %s %s, want POST /api/v1/nodes", fleet.last.Method, fleet.last.Path)
	}
	if fleet.last.UserID != testUserID {
		t.Errorf("Fleet request user = %q, want the caller %q", fleet.last.UserID, testUserID)
	}
	var sent map[string]any
	if err := json.Unmarshal(fleet.last.Body, &sent); err != nil || sent["workspace_id"] != testWorkspaceID {
		t.Errorf("Fleet request body = %s, want workspace_id %s", fleet.last.Body, testWorkspaceID)
	}

	// A second call returns the node that exists and makes no second one.
	code, again, body := callEnsure(t, h)
	if code != http.StatusOK || again != got {
		t.Fatalf("second call: %d %s, want the same answer as the first (%+v)", code, body, got)
	}
	if fleet.creates != 1 {
		t.Fatalf("second call made a node: %d nodes, want 1", fleet.creates)
	}
	if fleet.posts != 2 {
		t.Fatalf("%d Fleet requests after two calls, want one per request", fleet.posts)
	}
}

func TestManagedMachineEnsureConcurrentCallsMakeOneNode(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	fleet := newFakeFleet()
	h := managedMachineHandler(true, true, fleet)
	const callers = 8
	results := make([]ensureResult, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			h.EnsureManagedMachine(w, newRequest("POST", "/api/managed-machine/ensure", nil))
			_ = json.Unmarshal(w.Body.Bytes(), &results[i])
		}()
	}
	wg.Wait()
	if fleet.creates != 1 {
		t.Fatalf("%d concurrent calls made %d nodes, want 1", callers, fleet.creates)
	}
	if fleet.posts != callers {
		t.Fatalf("%d concurrent calls sent %d Fleet requests, want one each", callers, fleet.posts)
	}
	for i, got := range results {
		if got.Status != "preparing" {
			t.Errorf("caller %d got %+v, want preparing", i, got)
		}
	}
}

func TestManagedMachineEnsureStatusMapping(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	for nodeStatus, want := range map[string]string{
		"running":     "running",
		"pending":     "preparing",
		"launching":   "preparing",
		"stopped":     "preparing",
		"stopping":    "preparing",
		"failed":      "failed",
		"terminating": "failed",
		// A status this server does not know is not shown as a state of the node.
		"hibernating": "unavailable",
		"":            "unavailable",
	} {
		t.Run("node_"+nodeStatus, func(t *testing.T) {
			fleet := newFakeFleet()
			fleet.status = nodeStatus
			code, got, body := callEnsure(t, managedMachineHandler(true, true, fleet))
			if code != http.StatusOK || got.Status != want {
				t.Fatalf("node %q: %d %s, want status %q", nodeStatus, code, body, want)
			}
		})
	}
}

func TestManagedMachineEnsureFleetAnswers(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	t.Run("cap reached", func(t *testing.T) {
		fleet := newFakeFleet()
		fleet.reply = fleetReply(http.StatusConflict, `{"code":"cap_reached","error":"the maximum number of machines is reached"}`)
		code, got, body := callEnsure(t, managedMachineHandler(true, true, fleet))
		if code != http.StatusOK || got.Status != "unavailable" || got.Reason != "cap_reached" {
			t.Fatalf("cap: %d %s, want 200 unavailable with reason cap_reached", code, body)
		}
	})
	t.Run("running node has no reason", func(t *testing.T) {
		fleet := newFakeFleet()
		fleet.status = "running"
		_, got, body := callEnsure(t, managedMachineHandler(true, true, fleet))
		if got.Status != "running" || got.Reason != "" {
			t.Fatalf("running: %s, want running with an empty reason", body)
		}
		if !strings.Contains(body, `"reason"`) {
			t.Fatalf("running: %s, want the reason key present", body)
		}
	})
	t.Run("caller may not manage the workspace machine", func(t *testing.T) {
		fleet := newFakeFleet()
		fleet.reply = fleetReply(http.StatusForbidden, `{"code":"forbidden","error":"only an owner or admin of the workspace can manage its machine"}`)
		if code, _, body := callEnsure(t, managedMachineHandler(true, true, fleet)); code != http.StatusForbidden {
			t.Fatalf("fleet 403: %d %s, want 403", code, body)
		}
	})
	t.Run("fleet error", func(t *testing.T) {
		fleet := newFakeFleet()
		fleet.reply = fleetReply(http.StatusBadGateway, `{"code":"driver_failed","error":"the machine host could not do this"}`)
		code, got, body := callEnsure(t, managedMachineHandler(true, true, fleet))
		if code != http.StatusOK || got.Status != "unavailable" {
			t.Fatalf("fleet 502: %d %s, want 200 unavailable", code, body)
		}
		if strings.Contains(body, "machine host") {
			t.Errorf("the Fleet's own error text reached the user: %s", body)
		}
	})
	t.Run("fleet unreachable", func(t *testing.T) {
		fleet := newFakeFleet()
		fleet.err = errors.New("dial tcp: connection refused")
		code, got, body := callEnsure(t, managedMachineHandler(true, true, fleet))
		if code != http.StatusOK || got.Status != "unavailable" {
			t.Fatalf("transport error: %d %s, want 200 unavailable", code, body)
		}
		if strings.Contains(body, "refused") {
			t.Errorf("the transport error reached the user: %s", body)
		}
	})
	t.Run("fleet not configured", func(t *testing.T) {
		h := managedMachineHandler(true, true, nil)
		h.CloudRuntime = nil
		if code, got, body := callEnsure(t, h); code != http.StatusOK || got.Status != "unavailable" {
			t.Fatalf("no fleet: %d %s, want 200 unavailable", code, body)
		}
	})
	t.Run("unreadable node", func(t *testing.T) {
		fleet := newFakeFleet()
		fleet.reply = fleetReply(http.StatusOK, `not json`)
		if code, got, body := callEnsure(t, managedMachineHandler(true, true, fleet)); code != http.StatusOK || got.Status != "unavailable" {
			t.Fatalf("garbled node: %d %s, want 200 unavailable", code, body)
		}
	})
}

// seedManagedRuntime inserts a runtime a managed node registered, owned by
// ownerID.
func seedManagedRuntime(t *testing.T, name, ownerID string) string {
	t.Helper()
	return dbfx.Runtime(t, name, testutil.Cols{
		"owner_id":   ownerID,
		"visibility": "public",
		"metadata":   testutil.Raw(`'{"managed_node": true}'::jsonb`),
	})
}

func runtimeCall(t *testing.T, fn http.HandlerFunc, userID, method, runtimeID string, body any) *httptest.ResponseRecorder {
	t.Helper()
	req := withURLParam(newRequestAs(userID, method, "/api/runtimes/"+runtimeID, body), "runtimeId", runtimeID)
	w := httptest.NewRecorder()
	fn(w, req)
	return w
}

// The runtime of a managed node is the platform's. Nobody who reaches the
// normal runtime routes changes, shares or deletes it: not the member who
// would own an ordinary runtime, not the workspace owner.
func TestManagedMachineRuntimeCannotBeChangedByUsers(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	member := seedSecurityTestOwner(t, "managed-runtime-member")
	other := seedSecurityTestOwner(t, "managed-runtime-other")

	// Control: the same member can change a runtime that is theirs and not managed.
	plain := dbfx.Runtime(t, "plain-runtime", testutil.Cols{"owner_id": member})
	if w := runtimeCall(t, testHandler.UpdateAgentRuntime, member, "PATCH", plain, map[string]any{"custom_name": "mine"}); w.Code != http.StatusOK {
		t.Fatalf("control: member edits their own runtime: %d %s, want 200", w.Code, w.Body.String())
	}

	managed := seedManagedRuntime(t, "managed-runtime", member)
	for _, actor := range []struct{ name, id string }{
		{"member who owns the row", member},
		{"workspace owner", testUserID},
	} {
		t.Run(actor.name, func(t *testing.T) {
			for _, tc := range []struct {
				op   string
				fn   http.HandlerFunc
				verb string
				body any
			}{
				{"edit", testHandler.UpdateAgentRuntime, "PATCH", map[string]any{"custom_name": "renamed"}},
				{"share with a member", testHandler.UpdateAgentRuntime, "PATCH", map[string]any{"visibility": "private", "shared_with": []string{other}}},
				{"make private", testHandler.UpdateAgentRuntime, "PATCH", map[string]any{"visibility": "private"}},
				{"delete", testHandler.DeleteAgentRuntime, "DELETE", nil},
				{"unbind and delete", testHandler.UnbindAgentsAndDeleteRuntime, "POST", map[string]any{"expected_active_agent_ids": []string{}}},
				{"revoke workspace access", testHandler.RevokeRuntimeWorkspaceAccess, "POST", map[string]any{
					"shared_with": []string{}, "expected_nonowner_agent_ids": []string{}, "expected_task_ids": []string{},
				}},
			} {
				if w := runtimeCall(t, tc.fn, actor.id, tc.verb, managed, tc.body); w.Code != http.StatusForbidden {
					t.Errorf("%s: %s %d %s, want 403", actor.name, tc.op, w.Code, w.Body.String())
				}
			}
		})
	}

	var visibility, name string
	var shared int
	dbfx.QueryRow(t, `SELECT visibility, COALESCE(custom_name, ''), COALESCE(cardinality(shared_with), 0) FROM agent_runtime WHERE id = $1`, managed).Scan(&visibility, &name, &shared)
	if visibility != "public" || name != "" || shared != 0 {
		t.Fatalf("managed runtime changed: visibility %q, custom name %q, %d shared; want public, none, 0", visibility, name, shared)
	}
}

// A runtime registered by a node token is marked managed and shared to the
// whole workspace; a runtime registered with a user credential is neither.
func TestManagedMachineNodeRegistersASharedManagedRuntime(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	cleanup := func(daemonID string) {
		dbfx.Cleanup(t, `DELETE FROM agent_runtime WHERE workspace_id = $1 AND daemon_id = $2`, testWorkspaceID, daemonID)
	}
	register := func(daemonID string) map[string]any {
		return map[string]any{
			"workspace_id": testWorkspaceID,
			"daemon_id":    daemonID,
			"device_name":  "managed-node-test",
			"runtimes":     []map[string]any{{"name": "claude", "type": "claude", "version": "1.0.0", "status": "online"}},
		}
	}

	cleanup("managed-node-daemon")
	reg := nodeTokenCall(t, testHandler.DaemonRegister, "POST", "/api/daemon/register", register("managed-node-daemon"))
	if reg.Code != http.StatusOK {
		t.Fatalf("node register: %d %s", reg.Code, reg.Body.String())
	}
	var regResp struct {
		Runtimes []struct {
			ID string `json:"id"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(reg.Body.Bytes(), &regResp); err != nil || len(regResp.Runtimes) != 1 {
		t.Fatalf("node register response: %v %s", err, reg.Body.String())
	}
	nodeRuntime := regResp.Runtimes[0].ID

	var managed bool
	var visibility string
	dbfx.QueryRow(t, `SELECT COALESCE((metadata->>'managed_node')::boolean, false), visibility FROM agent_runtime WHERE id = $1`, nodeRuntime).Scan(&managed, &visibility)
	if !managed || visibility != "public" {
		t.Fatalf("node runtime: managed_node %v, visibility %q; want true and public", managed, visibility)
	}

	// Every member of the workspace can use it.
	member := seedSecurityTestOwner(t, "managed-runtime-user")
	w := httptest.NewRecorder()
	testHandler.ListAgentRuntimes(w, newRequestAs(member, "GET", "/api/runtimes", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list runtimes as a member: %d %s", w.Code, w.Body.String())
	}
	var listed []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	found := false
	for _, rt := range listed {
		found = found || rt.ID == nodeRuntime
	}
	if !found {
		t.Fatalf("a plain member does not see the node's runtime %s in %s", nodeRuntime, w.Body.String())
	}

	// A second registration of the same node keeps both.
	if again := nodeTokenCall(t, testHandler.DaemonRegister, "POST", "/api/daemon/register", register("managed-node-daemon")); again.Code != http.StatusOK {
		t.Fatalf("node re-register: %d %s", again.Code, again.Body.String())
	}
	dbfx.QueryRow(t, `SELECT COALESCE((metadata->>'managed_node')::boolean, false), visibility FROM agent_runtime WHERE id = $1`, nodeRuntime).Scan(&managed, &visibility)
	if !managed || visibility != "public" {
		t.Fatalf("after re-register: managed_node %v, visibility %q; want true and public", managed, visibility)
	}

	// Control: a user's own daemon is neither managed nor shared.
	cleanup("user-daemon")
	uw := httptest.NewRecorder()
	testHandler.DaemonRegister(uw, newRequest("POST", "/api/daemon/register", register("user-daemon")))
	if uw.Code != http.StatusOK {
		t.Fatalf("user register: %d %s", uw.Code, uw.Body.String())
	}
	var userRuntime string
	dbfx.QueryRow(t, `SELECT id FROM agent_runtime WHERE workspace_id = $1 AND daemon_id = 'user-daemon'`, testWorkspaceID).Scan(&userRuntime)
	dbfx.QueryRow(t, `SELECT COALESCE((metadata->>'managed_node')::boolean, false), visibility FROM agent_runtime WHERE id = $1`, userRuntime).Scan(&managed, &visibility)
	if managed || visibility != "private" {
		t.Fatalf("user runtime: managed_node %v, visibility %q; want false and private", managed, visibility)
	}
}

// A task that fails because the workspace used its model allowance gets its
// own reason and is not retried. The control row proves the harness would
// see a retry for a reason that is retried.
func TestManagedMachineModelCapFailureIsNotRetried(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	const capError = `API Error: 402 {"error":{"type":"billing_error","message":"model_cap_reached"}}`

	failOne := func(t *testing.T, label, sentReason, errMsg string) (reason string, rows int) {
		t.Helper()
		runtimeID := dbfx.Runtime(t, "model-cap-runtime-"+label)
		agentID := dbfx.Agent(t, "model-cap-agent-"+label, runtimeID)
		issueID := dbfx.Issue(t, "model cap "+label, testutil.Cols{"assignee_type": "agent", "assignee_id": agentID})
		t.Cleanup(func() {
			testPool.Exec(context.Background(), `DELETE FROM agent_task_queue WHERE issue_id = $1`, issueID)
		})
		taskID := dbfx.Task(t, agentID, testutil.Cols{
			"issue_id": issueID, "runtime_id": runtimeID, "status": "running", "attempt": 1, "max_attempts": 2,
		})
		if _, err := testHandler.TaskService.FailTask(ctx, parseUUID(taskID), errMsg, "", "", "", sentReason, false, "", ""); err != nil {
			t.Fatalf("FailTask: %v", err)
		}
		if err := testPool.QueryRow(ctx, `SELECT COALESCE(failure_reason, '') FROM agent_task_queue WHERE id = $1`, taskID).Scan(&reason); err != nil {
			t.Fatalf("read failure reason: %v", err)
		}
		if err := testPool.QueryRow(ctx, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND id <> $2`, issueID, taskID).Scan(&rows); err != nil {
			t.Fatalf("count other tasks: %v", err)
		}
		return reason, rows
	}

	// Control: a reason that is retried leaves a retry task behind.
	if _, rows := failOne(t, "control", "timeout", "run timed out"); rows != 1 {
		t.Fatalf("control: %d other tasks after a timeout, want the 1 retry", rows)
	}

	for _, sent := range []string{"", "agent_error.provider_quota_limit", "agent_error.unknown"} {
		t.Run("daemon_reason_"+sent, func(t *testing.T) {
			reason, rows := failOne(t, "cap"+strings.NewReplacer(".", "-", "_", "-").Replace(sent), sent, capError)
			if reason != "model_cap_reached" {
				t.Fatalf("failure_reason = %q, want model_cap_reached", reason)
			}
			if rows != 0 {
				t.Fatalf("%d retry tasks after the cap, want none", rows)
			}
		})
	}
}
