package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/managedagent"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// Managed agent tests.
// They need DATABASE_URL like the rest of this package. They are compiled by
// go vet here but were not run in this environment.

// managedTestOtherUser is a user ID that is not the operator in these tests.
const managedTestOtherUser = "00000000-0000-4000-8000-00000000beef"

// handlerForManagedViewer returns the shared test handler configured with the
// given operator and flag state.
func handlerForManagedViewer(t *testing.T, operatorUserID string, flagOn bool) *Handler {
	t.Helper()
	h := *testHandler
	h.cfg.ManagedAgentOperatorUserID = operatorUserID
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.ManagedAgents, featureflag.Rule{Default: flagOn})
	h.FeatureFlags = featureflag.NewService(p)
	return &h
}

// insertManagedRowForTest marks agentID as managed on runtimeID. The row is
// removed on cleanup because managed_agent has no foreign key to agent.
func insertManagedRowForTest(t *testing.T, agentID, runtimeID string, freeTaskCap int) {
	t.Helper()
	dbfx.Exec(t, `INSERT INTO managed_agent (workspace_id, agent_id, runtime_id, free_task_cap, created_by)
		VALUES ($1, $2, $3, $4, $5)`, testWorkspaceID, agentID, runtimeID, freeTaskCap, testUserID)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM managed_agent WHERE agent_id = $1`, agentID)
	})
}

func getManagedTestAgent(t *testing.T, h *Handler, agentID string) map[string]any {
	t.Helper()
	req := withURLParam(newRequest("GET", "/agents/"+agentID, nil), "id", agentID)
	w := httptest.NewRecorder()
	h.GetAgent(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GetAgent: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	return rawJSONResponse(t, w.Body.Bytes())
}

// TestManagedAgentViewerGolden checks both viewpoints on one managed agent:
// the operator sees every field, a member sees none of the hidden ones, and the
// member sees managed: true.
func TestManagedAgentViewerGolden(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	runtimeID := handlerTestRuntimeID(t)
	agentID := createHandlerTestAgent(t, "managed-golden", []byte(`{"servers":{"s":{"command":"x"}}}`))
	if _, err := testPool.Exec(ctx, `UPDATE agent SET model = 'operator-model', custom_args = '["--flag"]'::jsonb,
		custom_env = '{"API_TOKEN": "v"}' WHERE id = $1`, agentID); err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	insertManagedRowForTest(t, agentID, runtimeID, 100)

	operator := handlerForManagedViewer(t, testUserID, true)
	member := handlerForManagedViewer(t, managedTestOtherUser, true)

	op := getManagedTestAgent(t, operator, agentID)
	if op["model"] != "operator-model" {
		t.Errorf("operator: model = %v, want operator-model", op["model"])
	}
	if args, _ := op["custom_args"].([]any); len(args) != 1 {
		t.Errorf("operator: custom_args = %v, want one entry", op["custom_args"])
	}
	if op["mcp_config"] == nil {
		t.Errorf("operator: mcp_config must be visible")
	}
	if op["has_custom_env"] != true {
		t.Errorf("operator: has_custom_env = %v, want true", op["has_custom_env"])
	}
	if op["managed"] != true {
		t.Errorf("operator: managed = %v, want true", op["managed"])
	}

	mem := getManagedTestAgent(t, member, agentID)
	if mem["model"] != "" {
		t.Errorf("member: model = %v, want blank", mem["model"])
	}
	if args, ok := mem["custom_args"].([]any); !ok || len(args) != 0 {
		t.Errorf("member: custom_args = %v, want empty list", mem["custom_args"])
	}
	if mem["mcp_config"] != nil {
		t.Errorf("member: mcp_config = %v, want null", mem["mcp_config"])
	}
	if mem["has_custom_env"] != false {
		t.Errorf("member: has_custom_env = %v, want false", mem["has_custom_env"])
	}
	if mem["custom_env_key_count"] != float64(0) {
		t.Errorf("member: custom_env_key_count = %v, want 0", mem["custom_env_key_count"])
	}
	if mem["managed"] != true {
		t.Errorf("member: managed = %v, want true", mem["managed"])
	}
	for _, key := range []string{"model", "custom_args", "mcp_config", "has_custom_env", "custom_env_key_count"} {
		if _, ok := mem[key]; !ok {
			t.Errorf("member: key %q must stay in the JSON", key)
		}
	}
}

// TestManagedAgentRuntimeViewerGolden checks the runtime fields of the operator's
// runtime for both viewpoints.
func TestManagedAgentRuntimeViewerGolden(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := handlerTestRuntimeID(t)
	agentID := createHandlerTestAgent(t, "managed-runtime-golden", nil)
	insertManagedRowForTest(t, agentID, runtimeID, 100)

	var provider, deviceInfo string
	dbfx.QueryRow(t, `SELECT provider, device_info FROM agent_runtime WHERE id = $1`, runtimeID).Scan(&provider, &deviceInfo)
	if provider == "" {
		t.Fatalf("fixture runtime has no provider; the test would not prove hiding")
	}

	runtimeRow := func(h *Handler) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		h.ListAgentRuntimes(w, newRequest("GET", "/runtimes", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("ListAgentRuntimes: expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatalf("decode runtimes: %v", err)
		}
		for _, row := range rows {
			if row["id"] == runtimeID {
				return row
			}
		}
		t.Fatalf("runtime %s not in list", runtimeID)
		return nil
	}

	op := runtimeRow(handlerForManagedViewer(t, testUserID, true))
	if op["provider"] != provider {
		t.Errorf("operator: provider = %v, want %s", op["provider"], provider)
	}
	if op["device_info"] != deviceInfo {
		t.Errorf("operator: device_info = %v, want %q", op["device_info"], deviceInfo)
	}

	mem := runtimeRow(handlerForManagedViewer(t, managedTestOtherUser, true))
	if mem["provider"] != "" || mem["device_info"] != "" {
		t.Errorf("member: provider=%v device_info=%v, want blank", mem["provider"], mem["device_info"])
	}
	if mem["owner_id"] != nil {
		t.Errorf("member: owner_id = %v, want null", mem["owner_id"])
	}
	if meta, ok := mem["metadata"].(map[string]any); !ok || len(meta) != 0 {
		t.Errorf("member: metadata = %v, want empty object", mem["metadata"])
	}
}

// TestManagedAgentFlagOffStillHidesFields: the managed row decides what a member
// sees, not the managed_agents flag, because the enqueue trigger (migration 1161)
// acts on the row whatever the flag says.
func TestManagedAgentFlagOffStillHidesFields(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	agentID := createHandlerTestAgent(t, "managed-flag-off", nil)
	if _, err := testPool.Exec(ctx, `UPDATE agent SET model = 'visible-model' WHERE id = $1`, agentID); err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 100)

	got := getManagedTestAgent(t, handlerForManagedViewer(t, managedTestOtherUser, false), agentID)
	if got["model"] != "" {
		t.Errorf("flag off: model = %v, want blank", got["model"])
	}
	if got["managed"] != true {
		t.Errorf("flag off: managed = %v, want true", got["managed"])
	}
	if op := getManagedTestAgent(t, handlerForManagedViewer(t, testUserID, false), agentID); op["model"] != "visible-model" {
		t.Errorf("flag off, operator: model = %v, want visible-model", op["model"])
	}
}

// TestManagedAgentPlainAgentUnchanged: a non-managed agent keeps its model and
// has no managed key for a member, with the flag on.
func TestManagedAgentPlainAgentUnchanged(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	agentID := createHandlerTestAgent(t, "plain-agent-model", nil)
	if _, err := testPool.Exec(ctx, `UPDATE agent SET model = 'plain-model' WHERE id = $1`, agentID); err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	got := getManagedTestAgent(t, handlerForManagedViewer(t, managedTestOtherUser, true), agentID)
	if got["model"] != "plain-model" {
		t.Errorf("plain agent: model = %v, want plain-model", got["model"])
	}
	if _, ok := got["managed"]; ok {
		t.Errorf("plain agent: managed must be absent, got %v", got["managed"])
	}
}

// TestManagedAgentMemberCannotWrite: a non-operator who can otherwise manage the
// agent gets 403 on update, archive and restore (D12).
func TestManagedAgentMemberCannotWrite(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	agentID := createHandlerTestAgent(t, "managed-no-write", nil)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 100)
	member := handlerForManagedViewer(t, managedTestOtherUser, true)

	update := withURLParam(newRequest("PUT", "/agents/"+agentID, map[string]any{"name": "renamed"}), "id", agentID)
	w := httptest.NewRecorder()
	member.UpdateAgent(w, update)
	if w.Code != http.StatusForbidden {
		t.Errorf("update: expected 403, got %d: %s", w.Code, w.Body.String())
	}

	archive := withURLParam(newRequest("POST", "/agents/"+agentID+"/archive", nil), "id", agentID)
	w = httptest.NewRecorder()
	member.ArchiveAgent(w, archive)
	if w.Code != http.StatusForbidden {
		t.Errorf("archive: expected 403, got %d: %s", w.Code, w.Body.String())
	}

	restore := withURLParam(newRequest("POST", "/agents/"+agentID+"/restore", nil), "id", agentID)
	w = httptest.NewRecorder()
	member.RestoreAgent(w, restore)
	if w.Code != http.StatusForbidden {
		t.Errorf("restore: expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

func managedCreateBody(runtimeID string, extra map[string]any) map[string]any {
	body := map[string]any{
		"name":       "managed-create",
		"runtime_id": runtimeID,
		"model":      "operator-model",
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

func setRuntimeStatusForTest(t *testing.T, runtimeID, status string) {
	t.Helper()
	var previous string
	dbfx.QueryRow(t, `SELECT status FROM agent_runtime WHERE id = $1`, runtimeID).Scan(&previous)
	dbfx.Exec(t, `UPDATE agent_runtime SET status = $1 WHERE id = $2`, status, runtimeID)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `UPDATE agent_runtime SET status = $1 WHERE id = $2`, previous, runtimeID)
	})
}

// TestCreateManagedAgentRoute covers the M3 create route: the flag gate (404),
// the operator gate (403), the free_task_cap field (400), the runtime status
// check (409, with no agent left behind), and the success path (201 and a
// managed row written by the operator).
func TestCreateManagedAgentRoute(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := handlerTestRuntimeID(t)
	setRuntimeStatusForTest(t, runtimeID, "online")

	post := func(h *Handler, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/managed-agents", &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User-ID", testUserID)
		req.Header.Set("X-Workspace-ID", testWorkspaceID)
		w := httptest.NewRecorder()
		h.CreateManagedAgent(w, req)
		return w
	}

	t.Run("flag off answers 404", func(t *testing.T) {
		w := post(handlerForManagedViewer(t, testUserID, false), managedCreateBody(runtimeID, map[string]any{"free_task_cap": 10}))
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("non-operator is refused", func(t *testing.T) {
		w := post(handlerForManagedViewer(t, managedTestOtherUser, true), managedCreateBody(runtimeID, map[string]any{"free_task_cap": 10}))
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
		}
	})

	operator := handlerForManagedViewer(t, testUserID, true)

	t.Run("free_task_cap is required and non-negative", func(t *testing.T) {
		if w := post(operator, managedCreateBody(runtimeID, nil)); w.Code != http.StatusBadRequest {
			t.Fatalf("missing cap: expected 400, got %d", w.Code)
		}
		if w := post(operator, managedCreateBody(runtimeID, map[string]any{"free_task_cap": -1})); w.Code != http.StatusBadRequest {
			t.Fatalf("negative cap: expected 400, got %d", w.Code)
		}
	})

	t.Run("offline runtime is refused and leaves no agent", func(t *testing.T) {
		setRuntimeStatusForTest(t, runtimeID, "offline")
		var before int
		dbfx.QueryRow(t, `SELECT count(*) FROM agent WHERE workspace_id = $1`, testWorkspaceID).Scan(&before)

		w := post(operator, managedCreateBody(runtimeID, map[string]any{"free_task_cap": 10}))
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
		}
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got["error"] != "runtime is offline" {
			t.Fatalf("error body = %s, want error \"runtime is offline\"", w.Body.String())
		}
		var after int
		dbfx.QueryRow(t, `SELECT count(*) FROM agent WHERE workspace_id = $1`, testWorkspaceID).Scan(&after)
		if after != before {
			t.Fatalf("agent count changed from %d to %d on a refused create", before, after)
		}
		setRuntimeStatusForTest(t, runtimeID, "online")
	})

	t.Run("success writes the managed row and returns the agent", func(t *testing.T) {
		w := post(operator, managedCreateBody(runtimeID, map[string]any{"free_task_cap": 42}))
		if w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
		}
		agent := rawJSONResponse(t, w.Body.Bytes())
		agentID, _ := agent["id"].(string)
		if agentID == "" {
			t.Fatalf("response has no agent id: %s", w.Body.String())
		}
		t.Cleanup(func() {
			testPool.Exec(context.Background(), `DELETE FROM managed_agent WHERE agent_id = $1`, agentID)
			testPool.Exec(context.Background(), `DELETE FROM agent WHERE id = $1`, agentID)
		})

		var cap int
		var createdBy, storedRuntime string
		dbfx.QueryRow(t, `SELECT free_task_cap, created_by::text, runtime_id::text FROM managed_agent WHERE agent_id = $1`,
			agentID).Scan(&cap, &createdBy, &storedRuntime)
		if cap != 42 || createdBy != testUserID || storedRuntime != runtimeID {
			t.Fatalf("managed row = cap %d, created_by %s, runtime %s", cap, createdBy, storedRuntime)
		}
	})
}

// enqueueTaskForManagedTest enqueues one task for agentID through the production
// enqueue path. The issue is a fresh fixture assigned to the agent.
func enqueueTaskForManagedTest(t *testing.T, agentID string) error {
	t.Helper()
	issueID := dbfx.Issue(t, "managed enqueue gate")
	_, err := testHandler.TaskService.EnqueueTaskForIssue(context.Background(), db.Issue{
		ID:           parseUUID(issueID),
		WorkspaceID:  parseUUID(testWorkspaceID),
		AssigneeType: pgtype.Text{String: "agent", Valid: true},
		AssigneeID:   parseUUID(agentID),
		CreatorType:  "member",
		CreatorID:    parseUUID(testUserID),
		Priority:     "none",
	})
	return err
}

// requireRefusal fails the test unless err is the enqueue refusal with the code.
func requireRefusal(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("enqueue must be refused with %s, got no error", code)
	}
	if got := managedagent.RefusalCode(err); got != code {
		t.Fatalf("refusal code = %q (err %v), want %q", got, err, code)
	}
}

// TestManagedAgentPausedRefusesEnqueue is the pause check through the enqueue
// trigger (migration 1161). A control enqueue succeeds before the pause, so the
// refusal cannot come from a broken enqueue path.
func TestManagedAgentPausedRefusesEnqueue(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	agentID := createHandlerTestAgent(t, "managed-paused", nil)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 100)

	if err := enqueueTaskForManagedTest(t, agentID); err != nil {
		t.Fatalf("control enqueue before pause: %v", err)
	}
	if _, err := testPool.Exec(ctx, `UPDATE managed_agent SET status = 'paused' WHERE agent_id = $1`, agentID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	requireRefusal(t, enqueueTaskForManagedTest(t, agentID), managedagent.CodeManagedAgentPaused)

	var count int
	dbfx.QueryRow(t, `SELECT count(*) FROM agent_task_queue WHERE agent_id = $1`, agentID).Scan(&count)
	if count != 1 {
		t.Fatalf("paused agent got %d task rows, want only the control task", count)
	}
}

// TestManagedAgentFreeCapRefusesAtCap: a free managed agent with a cap of one
// takes one task and refuses the second with the cap code.
func TestManagedAgentFreeCapRefusesAtCap(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	agentID := createHandlerTestAgent(t, "managed-cap", nil)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 1)

	if err := enqueueTaskForManagedTest(t, agentID); err != nil {
		t.Fatalf("first task under a cap of one: %v", err)
	}
	requireRefusal(t, enqueueTaskForManagedTest(t, agentID), managedagent.CodeManagedAgentFreeTaskCapReached)
}

// TestManagedAgentMeteredIgnoresCap: once metered_from has passed, the cap no
// longer applies, even at zero.
func TestManagedAgentMeteredIgnoresCap(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	agentID := createHandlerTestAgent(t, "managed-metered", nil)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 0)
	if _, err := testPool.Exec(ctx, `UPDATE managed_agent SET billing_mode = 'metered', metered_from = now() - interval '1 hour'
		WHERE agent_id = $1`, agentID); err != nil {
		t.Fatalf("switch to metered: %v", err)
	}
	if err := enqueueTaskForManagedTest(t, agentID); err != nil {
		t.Fatalf("metered agent must not be capped: %v", err)
	}
}

// TestManagedAgentCapCountsWholeWorkspace: the cap counts the free tasks of every
// free managed agent in the workspace. A second agent with a cap of one is refused
// after the first agent's task.
func TestManagedAgentCapCountsWholeWorkspace(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	first := createHandlerTestAgent(t, "managed-ws-first", nil)
	insertManagedRowForTest(t, first, handlerTestRuntimeID(t), 5)
	second := createHandlerTestAgent(t, "managed-ws-second", nil)
	insertManagedRowForTest(t, second, handlerTestRuntimeID(t), 1)

	if err := enqueueTaskForManagedTest(t, first); err != nil {
		t.Fatalf("first agent task: %v", err)
	}
	requireRefusal(t, enqueueTaskForManagedTest(t, second), managedagent.CodeManagedAgentFreeTaskCapReached)
}

// TestBroadcastHidesManagedAgentFields: the WebSocket copy of a managed agent
// carries no model or configuration for any subscriber, while an unmanaged agent
// is broadcast unchanged.
func TestBroadcastHidesManagedAgentFields(t *testing.T) {
	managed := AgentResponse{ID: "a", Managed: true, Model: "operator-model", CustomArgs: []string{"--x"},
		HasCustomEnv: true, CustomEnvKeyCount: 2, McpConfig: json.RawMessage(`{"servers":{}}`)}
	out := broadcastAgentResponse(managed)
	if out.Model != "" || len(out.CustomArgs) != 0 || out.HasCustomEnv || out.CustomEnvKeyCount != 0 || out.McpConfig != nil {
		t.Fatalf("managed broadcast kept hidden fields: %+v", out)
	}
	if !out.Managed {
		t.Fatalf("managed broadcast must keep managed: true")
	}

	plain := AgentResponse{ID: "b", Model: "plain-model", CustomArgs: []string{"--x"}}
	if got := broadcastAgentResponse(plain); got.Model != "plain-model" || len(got.CustomArgs) != 1 {
		t.Fatalf("unmanaged broadcast changed: %+v", got)
	}
}
