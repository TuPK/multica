package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The workspace daily usage series has no agent column, so a member must not
// see the model of a managed agent's rows there. These tests need DATABASE_URL
// like the rest of this package.

func TestManagedAgentUsageDashboardDailyHidesModelFromMember(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	runtimeID := handlerTestRuntimeID(t)
	managedAgent := createHandlerTestAgent(t, "managed-usage-daily", nil)
	plainAgent := createHandlerTestAgent(t, "plain-usage-daily", nil)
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

	read := func(h *Handler) []DashboardUsageDailyResponse {
		t.Helper()
		w := httptest.NewRecorder()
		h.GetDashboardUsageDaily(w, newRequest("GET", "/api/dashboard/usage/daily?days=7", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GetDashboardUsageDaily: expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var rows []DashboardUsageDailyResponse
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatalf("decode dashboard daily: %v", err)
		}
		return rows
	}
	inputOf := func(rows []DashboardUsageDailyResponse, model string) (int64, int) {
		var sum int64
		var n int
		for _, row := range rows {
			if row.Model == model {
				sum += row.InputTokens
				n++
			}
		}
		return sum, n
	}
	totalInput := func(rows []DashboardUsageDailyResponse) int64 {
		var sum int64
		for _, row := range rows {
			sum += row.InputTokens
		}
		return sum
	}

	op := read(handlerForManagedViewer(t, testUserID, true))
	if sum, n := inputOf(op, managedUsageModelA); n != 1 || sum != 1000 {
		t.Errorf("operator: model %s rows = %d with input %d, want 1 row with 1000", managedUsageModelA, n, sum)
	}

	mem := read(handlerForManagedViewer(t, managedTestOtherUser, true))
	if _, n := inputOf(mem, managedUsageModelA); n != 0 {
		t.Errorf("member: model %s still visible in %d daily rows, want none", managedUsageModelA, n)
	}
	if sum, n := inputOf(mem, ""); n != 1 || sum != 1000 {
		t.Errorf("member: blank-model rows = %d with input %d, want 1 row with 1000", n, sum)
	}
	if sum, n := inputOf(mem, managedUsageModelB); n != 1 || sum != 300 {
		t.Errorf("member: unmanaged model %s rows = %d with input %d, want 1 row with 300", managedUsageModelB, n, sum)
	}
	if got, want := totalInput(mem), totalInput(op); got != want {
		t.Errorf("member: total input = %d, want %d (masking must not change totals)", got, want)
	}
}
