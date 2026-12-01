package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Usage model masking for managed agents. A viewer other than the operator
// sees a blank model on usage rows that belong to a managed agent, and rows
// that become identical are folded. These tests need DATABASE_URL like the rest
// of this package.

// The model names below are test values with no meaning of their own.
const (
	managedUsageModelA = "test-model-a"
	managedUsageModelB = "test-model-b"
)

// seedManagedUsageTask records one completed task on runtimeID for agentID, with
// one usage row for model. The task is removed on cleanup, which removes the
// usage row too. It returns the task ID.
func seedManagedUsageTask(t *testing.T, agentID, runtimeID, model string, input, output int64) string {
	t.Helper()
	issueID := dbfx.Issue(t, "managed usage fixture")
	var taskID string
	dbfx.QueryRow(t, `INSERT INTO agent_task_queue (agent_id, issue_id, runtime_id, status, created_at)
		VALUES ($1, $2, $3, 'completed', now()) RETURNING id`, agentID, issueID, runtimeID).Scan(&taskID)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM agent_task_queue WHERE id = $1`, taskID)
	})
	dbfx.Exec(t, `INSERT INTO task_usage (task_id, provider, model, input_tokens, output_tokens, created_at)
		VALUES ($1, 'test-provider', $2, $3, $4, now())`, taskID, model, input, output)
	return taskID
}

// rowsForAgent keeps the rows whose agent is agentID.
func rowsForAgent[T any](rows []T, agentOf func(T) string, agentID string) []T {
	var out []T
	for _, row := range rows {
		if agentOf(row) == agentID {
			out = append(out, row)
		}
	}
	return out
}

func getRuntimeUsageByAgentForManagedTest(t *testing.T, h *Handler, runtimeID string) []RuntimeUsageByAgentResponse {
	t.Helper()
	req := newRequest("GET", "/api/runtimes/"+runtimeID+"/usage/by-agent?days=30&tz=UTC", nil)
	req = withURLParam(req, "runtimeId", runtimeID)
	w := httptest.NewRecorder()
	h.GetRuntimeUsageByAgent(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GetRuntimeUsageByAgent: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var rows []RuntimeUsageByAgentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decode by-agent: %v", err)
	}
	return rows
}

// TestManagedAgentUsageByAgentHidesModelFromMember: the managed agent's model is
// blank for a non-operator, the operator sees it, and an unmanaged agent's model
// stays visible to the non-operator.
func TestManagedAgentUsageByAgentHidesModelFromMember(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := handlerTestRuntimeID(t)
	managedAgent := createHandlerTestAgent(t, "managed-usage-by-agent", nil)
	plainAgent := createHandlerTestAgent(t, "plain-usage-by-agent", nil)
	insertManagedRowForTest(t, managedAgent, runtimeID, 100)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelA, 1000, 10)
	seedManagedUsageTask(t, plainAgent, runtimeID, managedUsageModelB, 2000, 20)

	agentOf := func(r RuntimeUsageByAgentResponse) string { return r.AgentID }
	operator := handlerForManagedViewer(t, testUserID, true)
	member := handlerForManagedViewer(t, managedTestOtherUser, true)

	op := getRuntimeUsageByAgentForManagedTest(t, operator, runtimeID)
	if rows := rowsForAgent(op, agentOf, managedAgent); len(rows) != 1 || rows[0].Model != managedUsageModelA {
		t.Errorf("operator: managed agent rows = %+v, want one row with model %s", rows, managedUsageModelA)
	}

	mem := getRuntimeUsageByAgentForManagedTest(t, member, runtimeID)
	if rows := rowsForAgent(mem, agentOf, managedAgent); len(rows) != 1 || rows[0].Model != "" {
		t.Errorf("member: managed agent rows = %+v, want one row with a blank model", rows)
	} else if rows[0].InputTokens != 1000 {
		t.Errorf("member: managed agent input = %d, want 1000", rows[0].InputTokens)
	}
	if rows := rowsForAgent(mem, agentOf, plainAgent); len(rows) != 1 || rows[0].Model != managedUsageModelB {
		t.Errorf("member: unmanaged agent rows = %+v, want model %s kept", rows, managedUsageModelB)
	}
}

// TestManagedAgentUsageByAgentFoldsModelsForMember: two models of one managed
// agent fold into one row for a non-operator, with every counter summed. The
// operator still gets one row per model.
func TestManagedAgentUsageByAgentFoldsModelsForMember(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := handlerTestRuntimeID(t)
	managedAgent := createHandlerTestAgent(t, "managed-usage-fold", nil)
	insertManagedRowForTest(t, managedAgent, runtimeID, 100)
	// Separate tasks per model, so task_count is one per row.
	taskA := seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelA, 1000, 10)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelB, 500, 5)
	// Model A carries a provider cost; model B has none, so its tokens are uncosted.
	dbfx.Exec(t, `UPDATE task_usage SET cost_usd_ticks = 700 WHERE task_id = $1`, taskA)

	agentOf := func(r RuntimeUsageByAgentResponse) string { return r.AgentID }

	op := rowsForAgent(getRuntimeUsageByAgentForManagedTest(t, handlerForManagedViewer(t, testUserID, true), runtimeID), agentOf, managedAgent)
	if len(op) != 2 {
		t.Fatalf("operator: got %d rows, want 2 (one per model): %+v", len(op), op)
	}

	mem := rowsForAgent(getRuntimeUsageByAgentForManagedTest(t, handlerForManagedViewer(t, managedTestOtherUser, true), runtimeID), agentOf, managedAgent)
	if len(mem) != 1 {
		t.Fatalf("member: got %d rows, want 1 folded row: %+v", len(mem), mem)
	}
	got := mem[0]
	if got.Model != "" {
		t.Errorf("member: model = %q, want blank", got.Model)
	}
	if got.InputTokens != 1500 || got.OutputTokens != 15 {
		t.Errorf("member: tokens = %d in / %d out, want 1500 / 15", got.InputTokens, got.OutputTokens)
	}
	if got.CostUSDTicks != 700 {
		t.Errorf("member: cost_usd_ticks = %d, want 700", got.CostUSDTicks)
	}
	if got.UncostedInputTokens != 500 || got.UncostedOutputTokens != 5 {
		t.Errorf("member: uncosted = %d in / %d out, want 500 / 5", got.UncostedInputTokens, got.UncostedOutputTokens)
	}
	if got.TaskCount != 2 {
		t.Errorf("member: task_count = %d, want 2", got.TaskCount)
	}
}

// TestManagedAgentUsageFlagOffKeepsModels: with the managed_agents flag off, a
// non-operator sees the managed agent's models and rows exactly as before.
func TestManagedAgentUsageFlagOffKeepsModels(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := handlerTestRuntimeID(t)
	managedAgent := createHandlerTestAgent(t, "managed-usage-flag-off", nil)
	insertManagedRowForTest(t, managedAgent, runtimeID, 100)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelA, 1000, 10)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelB, 500, 5)

	mem := rowsForAgent(
		getRuntimeUsageByAgentForManagedTest(t, handlerForManagedViewer(t, managedTestOtherUser, false), runtimeID),
		func(r RuntimeUsageByAgentResponse) string { return r.AgentID },
		managedAgent)
	if len(mem) != 2 {
		t.Fatalf("flag off: got %d rows, want 2 unfolded rows: %+v", len(mem), mem)
	}
	models := map[string]int64{}
	for _, row := range mem {
		models[row.Model] = row.InputTokens
	}
	if models[managedUsageModelA] != 1000 || models[managedUsageModelB] != 500 {
		t.Errorf("flag off: models = %v, want %s=1000 and %s=500", models, managedUsageModelA, managedUsageModelB)
	}
}

// TestManagedAgentUsageDashboardByAgentHidesModelFromMember covers the workspace
// by-agent dashboard endpoint, which reads the hourly rollup.
func TestManagedAgentUsageDashboardByAgentHidesModelFromMember(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	runtimeID := handlerTestRuntimeID(t)
	managedAgent := createHandlerTestAgent(t, "managed-usage-dashboard", nil)
	plainAgent := createHandlerTestAgent(t, "plain-usage-dashboard", nil)
	insertManagedRowForTest(t, managedAgent, runtimeID, 100)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelA, 1000, 10)
	seedManagedUsageTask(t, plainAgent, runtimeID, managedUsageModelB, 300, 3)

	t.Cleanup(func() {
		testPool.Exec(ctx, `DELETE FROM task_usage_hourly WHERE model IN ($1, $2)`, managedUsageModelA, managedUsageModelB)
	})
	if _, err := testPool.Exec(ctx, `
		SELECT rollup_task_usage_hourly_window('1970-01-01'::timestamptz, now() + interval '1 hour')
	`); err != nil {
		t.Fatalf("rollup window: %v", err)
	}

	read := func(h *Handler) []DashboardUsageByAgentResponse {
		t.Helper()
		w := httptest.NewRecorder()
		h.GetDashboardUsageByAgent(w, newRequest("GET", "/api/dashboard/usage/by-agent?days=7", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GetDashboardUsageByAgent: expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var rows []DashboardUsageByAgentResponse
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatalf("decode dashboard by-agent: %v", err)
		}
		return rows
	}
	agentOf := func(r DashboardUsageByAgentResponse) string { return r.AgentID }

	op := read(handlerForManagedViewer(t, testUserID, true))
	if rows := rowsForAgent(op, agentOf, managedAgent); len(rows) != 1 || rows[0].Model != managedUsageModelA {
		t.Errorf("operator: managed agent rows = %+v, want model %s", rows, managedUsageModelA)
	}

	mem := read(handlerForManagedViewer(t, managedTestOtherUser, true))
	if rows := rowsForAgent(mem, agentOf, managedAgent); len(rows) != 1 || rows[0].Model != "" || rows[0].InputTokens != 1000 {
		t.Errorf("member: managed agent rows = %+v, want one blank-model row with 1000 input", rows)
	}
	if rows := rowsForAgent(mem, agentOf, plainAgent); len(rows) != 1 || rows[0].Model != managedUsageModelB {
		t.Errorf("member: unmanaged agent rows = %+v, want model %s kept", rows, managedUsageModelB)
	}
}

// TestManagedAgentUsageRuntimeByHourHidesModelsOnManagedRuntime: runtime-level
// usage has no agent column, so on a runtime that backs a managed agent every
// row is masked for a non-operator. Folding keeps the total input unchanged.
func TestManagedAgentUsageRuntimeByHourHidesModelsOnManagedRuntime(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := handlerTestRuntimeID(t)
	managedAgent := createHandlerTestAgent(t, "managed-usage-by-hour", nil)
	insertManagedRowForTest(t, managedAgent, runtimeID, 100)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelA, 1000, 10)
	seedManagedUsageTask(t, managedAgent, runtimeID, managedUsageModelB, 500, 5)

	byHour := func(h *Handler) []RuntimeUsageByHourResponse {
		t.Helper()
		req := newRequest("GET", "/api/runtimes/"+runtimeID+"/usage/by-hour?days=30&tz=UTC", nil)
		req = withURLParam(req, "runtimeId", runtimeID)
		w := httptest.NewRecorder()
		h.GetRuntimeUsageByHour(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GetRuntimeUsageByHour: expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var rows []RuntimeUsageByHourResponse
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatalf("decode by-hour: %v", err)
		}
		return rows
	}
	totalInput := func(rows []RuntimeUsageByHourResponse) int64 {
		var n int64
		for _, row := range rows {
			n += row.InputTokens
		}
		return n
	}

	op := byHour(handlerForManagedViewer(t, testUserID, true))
	mem := byHour(handlerForManagedViewer(t, managedTestOtherUser, true))
	for _, row := range mem {
		if row.Model != "" {
			t.Errorf("member: row for hour %d kept model %q, want blank", row.Hour, row.Model)
		}
	}
	if totalInput(mem) != totalInput(op) {
		t.Errorf("member total input = %d, operator total = %d; folding must keep the total", totalInput(mem), totalInput(op))
	}
	var seenA, seenB bool
	for _, row := range op {
		seenA = seenA || row.Model == managedUsageModelA
		seenB = seenB || row.Model == managedUsageModelB
	}
	if !seenA || !seenB {
		t.Errorf("operator: expected rows for both models, got %+v", op)
	}
}
