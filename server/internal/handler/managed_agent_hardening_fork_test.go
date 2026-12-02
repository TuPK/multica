package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/managedagent"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Managed agent hardening tests. In each test the workspace owner (testUserID)
// is the customer unless the handler is built with testUserID as the operator.

// managedAgentWithSecrets creates a managed agent that carries an env value.
func managedAgentWithSecrets(t *testing.T, name string) string {
	t.Helper()
	agentID := createHandlerTestAgent(t, name, nil)
	dbfx.Exec(t, `UPDATE agent SET custom_env = '{"API_TOKEN":"operator-secret"}'::jsonb WHERE id = $1`, agentID)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 100)
	return agentID
}

func envRequest(method, agentID string, body any) *http.Request {
	return withURLParam(newRequest(method, "/api/agents/"+agentID+"/env", body), "id", agentID)
}

// A1: the customer's workspace owner, and the customer's agent owner, cannot read
// or write the env of a managed agent. The operator still can.
func TestManagedAgentEnvIsOperatorOnly(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	agentID := managedAgentWithSecrets(t, "managed-env")
	customer := handlerForManagedViewer(t, managedTestOtherUser, true)
	operator := handlerForManagedViewer(t, testUserID, true)

	rec := httptest.NewRecorder()
	customer.GetAgentEnv(rec, envRequest(http.MethodGet, agentID, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("customer GET env = %d %s, want 403", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	customer.UpdateAgentEnv(rec, envRequest(http.MethodPut, agentID, map[string]any{"custom_env": map[string]string{"API_TOKEN": "stolen"}}))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("customer PUT env = %d %s, want 403", rec.Code, rec.Body.String())
	}
	var stored string
	dbfx.QueryRow(t, `SELECT custom_env->>'API_TOKEN' FROM agent WHERE id = $1`, agentID).Scan(&stored)
	if stored != "operator-secret" {
		t.Fatalf("customer PUT changed the env to %q", stored)
	}

	// The agent's own human owner is refused too.
	ownerID := createPermissionTestMember(t, "managed-env-owner@delegora.test")
	dbfx.Exec(t, `UPDATE agent SET owner_id = $1 WHERE id = $2`, ownerID, agentID)
	rec = httptest.NewRecorder()
	req := envRequest(http.MethodGet, agentID, nil)
	req.Header.Set("X-User-ID", ownerID)
	customer.GetAgentEnv(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("agent owner GET env = %d %s, want 403", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	operator.GetAgentEnv(rec, envRequest(http.MethodGet, agentID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("operator GET env = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var got AgentEnvResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.CustomEnv["API_TOKEN"] != "operator-secret" {
		t.Fatalf("operator env = %s (%v)", rec.Body.String(), err)
	}
	rec = httptest.NewRecorder()
	operator.UpdateAgentEnv(rec, envRequest(http.MethodPut, agentID, map[string]any{"custom_env": map[string]string{"API_TOKEN": "rotated"}}))
	if rec.Code != http.StatusOK {
		t.Fatalf("operator PUT env = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

// A1: copying secrets from a managed agent into a new agent reads the same env,
// so it is refused for the customer.
func TestManagedAgentSecretsCannotBeCopied(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	sourceID := managedAgentWithSecrets(t, "managed-copy-source")
	customer := handlerForManagedViewer(t, managedTestOtherUser, true)

	body := map[string]any{
		"name":                       "copy-target-" + uuid.NewString(),
		"runtime_id":                 handlerTestRuntimeID(t),
		"visibility":                 "private",
		"copy_secrets_from_agent_id": sourceID,
	}
	rec := httptest.NewRecorder()
	customer.CreateAgent(rec, newRequest(http.MethodPost, "/api/agents", body))
	if rec.Code != http.StatusForbidden {
		t.Cleanup(func() {
			var resp AgentResponse
			if json.Unmarshal(rec.Body.Bytes(), &resp) == nil && resp.ID != "" {
				testPool.Exec(context.Background(), `DELETE FROM agent WHERE id = $1`, resp.ID)
			}
		})
		t.Fatalf("customer copy of managed secrets = %d %s, want 403", rec.Code, rec.Body.String())
	}
}

// A2: the customer cannot add, toggle, remove or read the details of the MCP
// bindings of a managed agent.
func TestManagedAgentMcpBindingsAreOperatorOnly(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	serverID := createWorkspaceMcpServerForTest(t, "managed-linear", workspaceMcpTestEntry)
	boundID := createWorkspaceMcpServerForTest(t, "managed-bound", workspaceMcpTestEntry)
	agentID := managedAgentWithSecrets(t, "managed-mcp")
	dbfx.Exec(t, `INSERT INTO agent_mcp_server (agent_id, server_id) VALUES ($1, $2)`, agentID, boundID)
	customer := handlerForManagedViewer(t, managedTestOtherUser, true)
	operator := handlerForManagedViewer(t, testUserID, true)

	call := func(h *Handler, fn func(http.ResponseWriter, *http.Request), method, path string, body any, params ...string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		fn(rec, withURLParams(newRequest(method, path, body), params...))
		return rec
	}
	base := "/api/agents/" + agentID + "/mcp-servers"

	if rec := call(customer, customer.AddAgentMcpServer, http.MethodPost, base, map[string]any{"server_id": serverID}, "id", agentID); rec.Code != http.StatusForbidden {
		t.Errorf("customer add = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if rec := call(customer, customer.SetAgentMcpServerEnabled, http.MethodPut, base+"/"+boundID+"/enabled", map[string]any{"enabled": false}, "id", agentID, "serverId", boundID); rec.Code != http.StatusForbidden {
		t.Errorf("customer toggle = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if rec := call(customer, customer.RemoveAgentMcpServer, http.MethodDelete, base+"/"+boundID, nil, "id", agentID, "serverId", boundID); rec.Code != http.StatusForbidden {
		t.Errorf("customer remove = %d %s, want 403", rec.Code, rec.Body.String())
	}

	rec := call(customer, customer.ListAgentMcpServers, http.MethodGet, base, nil, "id", agentID)
	if rec.Code != http.StatusOK {
		t.Fatalf("customer list = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var customerView []WorkspaceMcpServerResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &customerView); err != nil || len(customerView) != 0 {
		t.Errorf("customer sees MCP bindings %s (%v), want none", rec.Body.String(), err)
	}

	rec = call(operator, operator.ListAgentMcpServers, http.MethodGet, base, nil, "id", agentID)
	var operatorView []WorkspaceMcpServerResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &operatorView); err != nil || len(operatorView) != 1 || operatorView[0].ID != boundID {
		t.Errorf("operator list = %s (%v), want the one binding", rec.Body.String(), err)
	}
	if rec := call(operator, operator.AddAgentMcpServer, http.MethodPost, base, map[string]any{"server_id": serverID}, "id", agentID); rec.Code != http.StatusOK {
		t.Errorf("operator add = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var bindings int
	dbfx.QueryRow(t, `SELECT count(*) FROM agent_mcp_server WHERE agent_id = $1`, agentID).Scan(&bindings)
	if bindings != 2 {
		t.Errorf("bindings after customer attempts and one operator add = %d, want 2", bindings)
	}
}

// A3: a squad-wide runtime change leaves managed agents where they are and names
// the reason.
func TestSetSquadRuntimeSkipsManagedAgents(t *testing.T) {
	e := newDigestEnv(t)
	squad := e.squad(t, "Managed runtime batch")
	target := dbfx.Runtime(t, "Target "+uuid.NewString(), testutil.Cols{
		"workspace_id": e.WorkspaceID, "provider": "codex", "visibility": "public", "owner_id": testUserID,
	})
	managedID := dbfx.Agent(t, "Managed "+uuid.NewString(), e.RuntimeID, testutil.Cols{"workspace_id": e.WorkspaceID, "owner_id": testUserID})
	dbfx.Exec(t, `INSERT INTO managed_agent (workspace_id, agent_id, runtime_id, free_task_cap, created_by)
		VALUES ($1, $2, $3, 100, $4)`, e.WorkspaceID, managedID, e.RuntimeID, testUserID)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM managed_agent WHERE agent_id = $1`, managedID)
	})
	plainID := dbfx.Agent(t, "Plain "+uuid.NewString(), e.RuntimeID, testutil.Cols{"workspace_id": e.WorkspaceID, "owner_id": testUserID})
	for _, id := range []string{managedID, plainID} {
		dbfx.SquadMember(t, squad, "agent", id)
	}

	// The operator is refused as well: a managed agent keeps its runtime.
	for _, h := range []*Handler{handlerForManagedViewer(t, managedTestOtherUser, true), handlerForManagedViewer(t, testUserID, true)} {
		var out SetSquadRuntimeResponse
		testutil.Call(t, h.SetSquadRuntime, asUser(setSquadRuntimeRequest(e.WorkspaceID, squad,
			map[string]any{"runtime_id": target}), testUserID)).Want(http.StatusOK).JSON(&out)
		if reason := resultIDs(out.Skipped)[managedID]; reason == "" {
			t.Fatalf("managed agent not skipped: updated %+v skipped %+v", out.Updated, out.Skipped)
		}
		if _, moved := resultIDs(out.Updated)[managedID]; moved {
			t.Fatalf("managed agent was reported as moved: %+v", out.Updated)
		}
		var runtimeID string
		dbfx.QueryRow(t, `SELECT runtime_id FROM agent WHERE id = $1`, managedID).Scan(&runtimeID)
		if runtimeID != e.RuntimeID {
			t.Fatalf("managed agent moved to runtime %s", runtimeID)
		}
		dbfx.Exec(t, `UPDATE agent SET runtime_id = $1 WHERE id = $2`, e.RuntimeID, plainID)
	}
}

// A4: the customer cannot edit, delete or restrict the runtime of a managed
// agent. The operator can edit it.
func TestManagedRuntimeWritesAreOperatorOnly(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := dbfx.Runtime(t, "Managed "+uuid.NewString(), testutil.Cols{
		"workspace_id": testWorkspaceID, "provider": "codex", "visibility": "public", "owner_id": testUserID,
	})
	agentID := createHandlerTestAgent(t, "managed-runtime-writes", nil)
	dbfx.Exec(t, `UPDATE agent SET runtime_id = $1 WHERE id = $2`, runtimeID, agentID)
	insertManagedRowForTest(t, agentID, runtimeID, 100)
	customer := handlerForManagedViewer(t, managedTestOtherUser, true)
	operator := handlerForManagedViewer(t, testUserID, true)

	rtReq := func(method string, body any) *http.Request {
		return withURLParam(newRequest(method, "/api/runtimes/"+runtimeID, body), "runtimeId", runtimeID)
	}
	rec := httptest.NewRecorder()
	customer.UpdateAgentRuntime(rec, rtReq(http.MethodPatch, map[string]any{"custom_name": "mine now"}))
	if rec.Code != http.StatusForbidden {
		t.Errorf("customer PATCH runtime = %d %s, want 403", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	customer.DeleteAgentRuntime(rec, rtReq(http.MethodDelete, nil))
	if rec.Code != http.StatusForbidden {
		t.Errorf("customer DELETE runtime = %d %s, want 403", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	customer.UnbindAgentsAndDeleteRuntime(rec, rtReq(http.MethodPost, map[string]any{"expected_active_agent_ids": []string{agentID}}))
	if rec.Code != http.StatusForbidden {
		t.Errorf("customer unbind-and-delete runtime = %d %s, want 403", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	customer.RevokeRuntimeWorkspaceAccess(rec, rtReq(http.MethodPost, map[string]any{"shared_with": []string{}}))
	if rec.Code != http.StatusForbidden {
		t.Errorf("customer revoke runtime access = %d %s, want 403", rec.Code, rec.Body.String())
	}
	var name *string
	dbfx.QueryRow(t, `SELECT custom_name FROM agent_runtime WHERE id = $1`, runtimeID).Scan(&name)
	if name != nil {
		t.Errorf("customer PATCH renamed the runtime to %q", *name)
	}
	var visibility string
	dbfx.QueryRow(t, `SELECT visibility FROM agent_runtime WHERE id = $1`, runtimeID).Scan(&visibility)
	if visibility != "public" {
		t.Errorf("customer revoke changed visibility to %q", visibility)
	}

	rec = httptest.NewRecorder()
	operator.UpdateAgentRuntime(rec, rtReq(http.MethodPatch, map[string]any{"custom_name": "operator name"}))
	if rec.Code != http.StatusOK {
		t.Errorf("operator PATCH runtime = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

// A5: the operator moves a managed agent to another runtime it owns, and
// managed_agent.runtime_id changes in the same update. Anyone else is refused,
// and so is a runtime the operator does not own. After the old runtime is
// deleted the operator binds the agent again.
func TestManagedAgentRuntimeMovesWithTheOperator(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	current := handlerTestRuntimeID(t)
	runtimeOf := func(owner string) string {
		return dbfx.Runtime(t, "Move "+uuid.NewString(), testutil.Cols{
			"workspace_id": testWorkspaceID, "provider": "codex", "visibility": "public", "owner_id": owner,
		})
	}
	operatorRuntime, secondRuntime := runtimeOf(testUserID), runtimeOf(testUserID)
	customerRuntime := runtimeOf(createPermissionTestMember(t, "managed-move-customer@delegora.test"))
	agentID := createHandlerTestAgent(t, "managed-runtime-move", nil)
	insertManagedRowForTest(t, agentID, current, 100)
	operator := handlerForManagedViewer(t, testUserID, true)
	customer := handlerForManagedViewer(t, managedTestOtherUser, true)

	patch := func(h *Handler, runtimeID string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.UpdateAgent(rec, withURLParam(newRequest(http.MethodPatch, "/api/agents/"+agentID, map[string]any{"runtime_id": runtimeID}), "id", agentID))
		return rec
	}
	rows := func() (agentRuntime, managedRuntime string) {
		dbfx.QueryRow(t, `SELECT COALESCE(runtime_id::text, '') FROM agent WHERE id = $1`, agentID).Scan(&agentRuntime)
		dbfx.QueryRow(t, `SELECT runtime_id::text FROM managed_agent WHERE agent_id = $1`, agentID).Scan(&managedRuntime)
		return
	}
	want := func(step, agentRuntime, managedRuntime string) {
		t.Helper()
		if a, m := rows(); a != agentRuntime || m != managedRuntime {
			t.Fatalf("%s: agent runtime %s, managed_agent runtime %s; want %s and %s", step, a, m, agentRuntime, managedRuntime)
		}
	}

	if rec := patch(customer, operatorRuntime); rec.Code != http.StatusForbidden {
		t.Fatalf("customer moves the agent = %d %s, want 403", rec.Code, rec.Body.String())
	}
	want("after the customer's refused move", current, current)
	if rec := patch(operator, customerRuntime); rec.Code != http.StatusForbidden {
		t.Fatalf("operator moves the agent to a customer-owned runtime = %d %s, want 403", rec.Code, rec.Body.String())
	}
	want("after the refused move to a customer's runtime", current, current)

	if rec := patch(operator, operatorRuntime); rec.Code != http.StatusOK {
		t.Fatalf("operator moves the agent = %d %s, want 200", rec.Code, rec.Body.String())
	}
	want("after the operator's move", operatorRuntime, operatorRuntime)
	if rec := patch(operator, operatorRuntime); rec.Code != http.StatusOK {
		t.Fatalf("operator re-sends the current runtime = %d %s, want 200", rec.Code, rec.Body.String())
	}

	// The runtime is deleted with the agent on it; the agent keeps its row and
	// no runtime, and the operator can bind it again.
	rec := httptest.NewRecorder()
	operator.UnbindAgentsAndDeleteRuntime(rec, withURLParam(newRequest(http.MethodPost, "/api/runtimes/"+operatorRuntime+"/unbind-agents-and-delete",
		map[string]any{"expected_active_agent_ids": []string{agentID}}), "runtimeId", operatorRuntime))
	if rec.Code != http.StatusOK {
		t.Fatalf("operator deletes the runtime = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if a, _ := rows(); a != "" {
		t.Fatalf("agent runtime after the runtime was deleted = %q, want none", a)
	}
	if rec := patch(operator, secondRuntime); rec.Code != http.StatusOK {
		t.Fatalf("operator binds the agent again = %d %s, want 200", rec.Code, rec.Body.String())
	}
	want("after the operator binds the agent again", secondRuntime, secondRuntime)
}

// A6: the model of a managed agent is blank in task usage for the customer, the
// rows that differ only by model fold, and the operator still sees the model.
func TestManagedAgentTaskUsageHidesModel(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	agentID := createHandlerTestAgent(t, "managed-task-usage", nil)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 100)
	plainID := createHandlerTestAgent(t, "plain-task-usage", nil)
	issueID := dbfx.Issue(t, "managed usage", testutil.Cols{"assignee_type": "agent", "assignee_id": agentID})
	taskOf := func(agent string) string {
		return dbfx.Task(t, agent, testutil.Cols{"runtime_id": handlerTestRuntimeID(t), "status": "completed", "issue_id": issueID})
	}
	managedTask, plainTask := taskOf(agentID), taskOf(plainID)
	for _, row := range []struct {
		task, model string
		tokens      int
		ticks       any
	}{
		{managedTask, "secret-model-a", 10, int64(100)},
		{managedTask, "secret-model-b", 20, int64(200)},
		{plainTask, "plain-model", 5, nil},
	} {
		dbfx.Insert(t, "task_usage", testutil.Cols{
			"task_id": row.task, "provider": "anthropic", "model": row.model,
			"input_tokens": row.tokens, "cost_usd_ticks": row.ticks,
		})
	}
	customer := handlerForManagedViewer(t, managedTestOtherUser, true)
	operator := handlerForManagedViewer(t, testUserID, true)

	usageByTask := func(h *Handler, handle func(http.ResponseWriter, *http.Request), req *http.Request) map[string][]TaskUsageData {
		var tasks []AgentTaskResponse
		testutil.Call(t, handle, req).Want(http.StatusOK).JSON(&tasks)
		out := map[string][]TaskUsageData{}
		for _, task := range tasks {
			out[task.ID] = task.Usage
		}
		return out
	}
	agentTasksReq := func() *http.Request {
		return withURLParam(newRequest(http.MethodGet, "/api/agents/"+agentID+"/tasks?include_usage=true", nil), "id", agentID)
	}
	issueTasksReq := func() *http.Request {
		return withURLParam(newRequest(http.MethodGet, "/api/issues/"+issueID+"/task-runs", nil), "id", issueID)
	}

	for name, get := range map[string]func(*Handler) map[string][]TaskUsageData{
		"agent tasks": func(h *Handler) map[string][]TaskUsageData {
			return usageByTask(h, h.ListAgentTasks, agentTasksReq())
		},
		"issue tasks": func(h *Handler) map[string][]TaskUsageData {
			return usageByTask(h, h.ListTasksByIssue, issueTasksReq())
		},
	} {
		got := get(customer)[managedTask]
		if len(got) != 1 || got[0].Model != "" || got[0].InputTokens != 30 || got[0].CostUsdTicks == nil || *got[0].CostUsdTicks != 300 {
			t.Errorf("%s: customer usage of the managed task = %+v, want one row with a blank model and the folded totals", name, got)
		}
		if name == "issue tasks" {
			if plain := get(customer)[plainTask]; len(plain) != 1 || plain[0].Model != "plain-model" {
				t.Errorf("%s: customer usage of the plain task = %+v, want its model kept", name, plain)
			}
		}
		if op := get(operator)[managedTask]; len(op) != 2 || op[0].Model == "" || op[1].Model == "" {
			t.Errorf("%s: operator usage = %+v, want both models", name, op)
		}
	}
}

// managedQueryCounter counts the queries that read the managed_agent table.
type managedQueryCounter struct {
	db.DBTX
	reads atomic.Int32
}

func (c *managedQueryCounter) note(sql string) {
	if strings.Contains(sql, "managed_agent") {
		c.reads.Add(1)
	}
}

func (c *managedQueryCounter) Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error) {
	c.note(sql)
	return c.DBTX.Query(ctx, sql, args...)
}

func (c *managedQueryCounter) QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row {
	c.note(sql)
	return c.DBTX.QueryRow(ctx, sql, args...)
}

func (c *managedQueryCounter) Exec(ctx context.Context, sql string, args ...interface{}) (pgconn.CommandTag, error) {
	c.note(sql)
	return c.DBTX.Exec(ctx, sql, args...)
}

// A7: listing agents reads the managed rows once, not once per agent.
func TestListAgentsReadsManagedRowsOnce(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	managedID := createHandlerTestAgent(t, "managed-list-0", nil)
	insertManagedRowForTest(t, managedID, handlerTestRuntimeID(t), 100)
	for i := 1; i < 4; i++ {
		createHandlerTestAgent(t, "managed-list-"+string(rune('0'+i)), nil)
	}
	counter := &managedQueryCounter{DBTX: testPool}
	h := handlerForManagedViewer(t, managedTestOtherUser, true)
	h.Queries = db.New(counter)

	var agents []AgentResponse
	testutil.Call(t, h.ListAgents, newRequest(http.MethodGet, "/api/agents", nil)).Want(http.StatusOK).JSON(&agents)
	if len(agents) < 4 {
		t.Fatalf("list returned %d agents, want at least the 4 fixtures", len(agents))
	}
	if got := counter.reads.Load(); got != 1 {
		t.Errorf("ListAgents read the managed rows %d times for %d agents, want 1", got, len(agents))
	}
	var found bool
	for _, a := range agents {
		if a.ID == managedID {
			found = a.Managed
		} else if a.Managed && strings.HasPrefix(a.Name, "managed-list-") {
			t.Errorf("plain agent %s is marked managed", a.Name)
		}
	}
	if !found {
		t.Errorf("the managed agent is not marked managed in the list")
	}
}

// A7: when the managed lookup fails, a plain agent is not reported as managed,
// and its operator fields stay hidden from a non-operator.
func TestAgentResponseManagedLookupFailureKeepsStateTrue(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	agentID := createHandlerTestAgent(t, "managed-lookup-fails", nil)
	dbfx.Exec(t, `UPDATE agent SET model = 'visible-model' WHERE id = $1`, agentID)
	agent, err := testHandler.Queries.GetAgent(context.Background(), parseUUID(agentID))
	if err != nil {
		t.Fatalf("load agent: %v", err)
	}
	failed, cancel := context.WithCancel(context.Background())
	cancel()

	h := handlerForManagedViewer(t, managedTestOtherUser, true)
	for name, resp := range map[string]AgentResponse{
		"single": h.agentToResponse(failed, agent),
		"batch":  h.agentToResponses(failed, []db.Agent{agent})[0],
	} {
		if resp.Managed {
			t.Errorf("%s: a failed lookup marked the agent managed", name)
		}
		h.redactManagedAgentForViewer(newRequest(http.MethodGet, "/api/agents/"+agentID, nil), &resp)
		if resp.Model != "" {
			t.Errorf("%s: a failed lookup left the model visible: %q", name, resp.Model)
		}
		if b := broadcastAgentResponse(h.agentToResponse(failed, agent)); b.Model != "" {
			t.Errorf("%s: a failed lookup left the model in the broadcast: %q", name, b.Model)
		}
	}
	// With the lookup working, the same agent shows its model.
	if resp := h.agentToResponse(context.Background(), agent); resp.Managed || resp.Model != "visible-model" {
		t.Errorf("plain agent after a good lookup: managed=%v model=%q", resp.Managed, resp.Model)
	}
}

// B11: the operator creates a managed agent only on a runtime the operator owns.
func TestCreateManagedAgentRequiresOperatorRuntime(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	customerUser := createPermissionTestMember(t, "managed-create-customer@delegora.test")
	customerRuntime := dbfx.Runtime(t, "Customer "+uuid.NewString(), testutil.Cols{
		"workspace_id": testWorkspaceID, "provider": "codex", "visibility": "public", "owner_id": customerUser, "status": "online",
	})
	ownerless := dbfx.Runtime(t, "Ownerless "+uuid.NewString(), testutil.Cols{
		"workspace_id": testWorkspaceID, "provider": "codex", "visibility": "public", "owner_id": nil, "status": "online",
	})
	operator := handlerForManagedViewer(t, testUserID, true)

	for name, runtimeID := range map[string]string{"customer-owned": customerRuntime, "ownerless": ownerless} {
		var before int
		dbfx.QueryRow(t, `SELECT count(*) FROM agent WHERE workspace_id = $1`, testWorkspaceID).Scan(&before)
		rec := httptest.NewRecorder()
		operator.CreateManagedAgent(rec, newRequest(http.MethodPost, "/api/managed-agents",
			managedCreateBody(runtimeID, map[string]any{"free_task_cap": 5})))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s runtime: expected 403, got %d: %s", name, rec.Code, rec.Body.String())
		}
		var after int
		dbfx.QueryRow(t, `SELECT count(*) FROM agent WHERE workspace_id = $1`, testWorkspaceID).Scan(&after)
		if after != before {
			t.Errorf("%s runtime: a refused create left %d new agents", name, after-before)
		}
	}
}

// pausedManagedAgent returns a managed agent the customer may invoke, paused by
// the operator. capReached is a free agent whose monthly allowance is zero.
func refusedManagedAgent(t *testing.T, name string, capReached bool) (agentID, code string) {
	t.Helper()
	agentID = createHandlerTestAgent(t, name, nil)
	if capReached {
		insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 0)
		return agentID, managedagent.CodeManagedAgentFreeTaskCapReached
	}
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 100)
	dbfx.Exec(t, `UPDATE managed_agent SET status = 'paused' WHERE agent_id = $1`, agentID)
	return agentID, managedagent.CodeManagedAgentPaused
}

// B1: a chat message to a managed agent that the trigger refuses answers 409 with
// the refusal code instead of a 500, and leaves no message behind.
func TestChatSendManagedRefusalIs409WithCode(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	for name, capReached := range map[string]bool{"paused": false, "free cap reached": true} {
		agentID, code := refusedManagedAgent(t, "managed-chat-"+strings.ReplaceAll(name, " ", "-"), capReached)
		sessionID := createHandlerTestChatSession(t, agentID)

		rec := httptest.NewRecorder()
		req := withURLParam(newRequest(http.MethodPost, "/api/chat/sessions/"+sessionID+"/messages", map[string]any{"content": "hello"}), "sessionId", sessionID)
		testHandler.SendChatMessage(rec, withChatTestWorkspaceCtx(t, req))
		if rec.Code != http.StatusConflict {
			t.Fatalf("%s: expected 409, got %d: %s", name, rec.Code, rec.Body.String())
		}
		var body struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != code || body.Error == "" {
			t.Errorf("%s: body = %s (%v), want code %q and a message", name, rec.Body.String(), err, code)
		}
		var messages int
		dbfx.QueryRow(t, `SELECT count(*) FROM chat_message WHERE chat_session_id = $1`, sessionID).Scan(&messages)
		if messages != 0 {
			t.Errorf("%s: a refused send left %d message(s)", name, messages)
		}
	}
}

// B1: a comment that mentions a refused managed agent reports the refusal code as
// the blocked reason of that trigger.
func TestCommentMentionManagedRefusalReportsCode(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	for name, capReached := range map[string]bool{"paused": false, "free cap reached": true} {
		agentID, code := refusedManagedAgent(t, "managed-mention-"+strings.ReplaceAll(name, " ", "-"), capReached)
		issueID := createMentionFixtureIssue(t, context.Background(), "managed mention "+name)
		if got := mentionAgentReasonCode(t, issueID, agentID); got != code {
			t.Errorf("%s: reason_code = %q, want %q", name, got, code)
		}
	}
}

// B1: quick-create with a refused managed agent answers 409 with the code.
func TestQuickCreateManagedRefusalIs409WithCode(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	agentID, code := refusedManagedAgent(t, "managed-quick-create", false)
	dbfx.Exec(t, `UPDATE agent_runtime SET metadata = '{"cli_version":"99.0.0"}'::jsonb WHERE id = $1`, handlerTestRuntimeID(t))
	rec := httptest.NewRecorder()
	testHandler.QuickCreateIssue(rec, newRequest(http.MethodPost, "/api/issues/quick-create", map[string]any{"prompt": "do the thing", "agent_id": agentID}))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != code {
		t.Errorf("body = %s (%v), want code %q", rec.Body.String(), err, code)
	}
}

// B1: the source-context quick-create writer maps the refusal to 409 and the code.
func TestSourceContextErrorMapsManagedRefusal(t *testing.T) {
	err := fmt.Errorf("create task: %w", &pgconn.PgError{Code: "P0001", Message: managedagent.CodeManagedAgentPaused})
	rec := httptest.NewRecorder()
	(&Handler{}).writeSourceContextError(rec, err, service.SourceContextLimitUsage{})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"managed_agent_paused"`) {
		t.Fatalf("got %d %s, want 409 with the code", rec.Code, rec.Body.String())
	}
}

// B2: a pack install that the rooms limit refuses answers 402 plan_limit_reached,
// and writes nothing.
func TestPackInstallRoomsLimitIs402(t *testing.T) {
	withPacks(t)
	setupHubImportTest(t)
	w := newPackWorkspace(t)
	setPlanLimitGates(t, w.ID, map[entitlement.GateName]int{entitlement.GateRooms: 0})
	before := packCounts(t, w.ID)

	files := packFixture(t, "native_bundle")
	preview := w.previewOK(t, files)
	resp := w.commit(t, w.AdminID, map[string]any{
		"digest": preview.Digest,
		"squad":  map[string]any{"name": "Limited desk"},
		"agents": w.createChoices("planner", "writer"),
		"leader": map[string]any{"agent": "planner"},
	})
	wantPlanLimit(t, resp, "rooms", 0, 0)
	sameCounts(t, "a refused install", before, packCounts(t, w.ID))
}

// B12: a managed agent takes no slot of the customer's agents limit. A workspace
// at its limit still gets the operator's managed agent, and still refuses an
// ordinary agent at that limit.
func TestManagedAgentTakesNoAgentsSlot(t *testing.T) {
	requirePlanLimitDB(t)
	ws := planLimitWorkspace(t)
	runtime := dbfx.Runtime(t, "managed-slot-runtime", testutil.Cols{
		"workspace_id": ws, "owner_id": testUserID, "provider": "codex", "visibility": "public", "status": "online",
	})
	dbfx.Agent(t, "customer-agent", runtime, testutil.Cols{"workspace_id": ws})
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateAgents: 1})
	operator := handlerForManagedViewer(t, testUserID, true)

	createManaged := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		operator.CreateManagedAgent(rec, planLimitRequest(ws, http.MethodPost, "/api/managed-agents",
			map[string]any{"name": name, "runtime_id": runtime, "free_task_cap": 5}))
		return rec
	}
	var managedIDs []string
	t.Cleanup(func() {
		for _, id := range managedIDs {
			testPool.Exec(context.Background(), `DELETE FROM managed_agent WHERE agent_id = $1`, id)
		}
	})
	for _, name := range []string{"managed-one", "managed-two"} {
		rec := createManaged(name)
		if rec.Code != http.StatusCreated {
			t.Fatalf("operator creates %s at the customer's limit = %d %s, want 201", name, rec.Code, rec.Body.String())
		}
		var created AgentResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
			t.Fatalf("decode managed agent: %v", err)
		}
		managedIDs = append(managedIDs, created.ID)
	}

	// The ordinary agent is still held to the limit: one live ordinary agent, limit one.
	wantPlanLimit(t, testutil.Call(t, operator.CreateAgent, planLimitRequest(ws, http.MethodPost, "/api/agents",
		map[string]any{"name": "ordinary", "runtime_id": runtime})), "agents", 1, 1)

	// Restoring an archived managed agent does not take a slot either.
	dbfx.Exec(t, `UPDATE agent SET archived_at = now() WHERE id = $1`, managedIDs[0])
	restore := testutil.WithURLParams(planLimitRequest(ws, http.MethodPost, "/api/agents/"+managedIDs[0]+"/restore", nil), "id", managedIDs[0])
	testutil.Call(t, operator.RestoreAgent, restore).Want(http.StatusOK)
}
