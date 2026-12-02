package handler

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// Managed-agent charge tests. The
// prices are test values, not business values: an FX of 2 VND per USD, a
// multiplier of 1, and a floor of 5 VND. They are picked so the expected amounts
// are easy to check by hand.

const (
	testChargeFX    = 2
	testChargeK     = 1
	testChargeFloor = 5
	// testChargeOneUSD is one USD in provider cost ticks.
	testChargeOneUSD int64 = 10_000_000_000
)

// setMeteringFlagForTest turns the managed_agents_metering flag on or off for the
// shared test handler's task service, and restores it when the test ends.
func setMeteringFlagForTest(t *testing.T, on bool) {
	t.Helper()
	previous := testHandler.TaskService.FeatureFlags
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.ManagedAgentsMetering, featureflag.Rule{Default: on})
	testHandler.TaskService.FeatureFlags = featureflag.NewService(p)
	t.Cleanup(func() { testHandler.TaskService.FeatureFlags = previous })
}

// insertPricingForTest inserts a pricing row effective ago before now. A nil fx
// leaves the FX value unset, as an operator row with a missing value does.
func insertPricingForTest(t *testing.T, ago time.Duration, fx *int) {
	t.Helper()
	var fxValue any
	if fx != nil {
		fxValue = *fx
	}
	effective := time.Now().Add(-ago)
	dbfx.Exec(t, `INSERT INTO managed_agent_pricing (effective_from, fx_vnd_per_usd, k, floor_vnd, monthly_fee_vnd, notice_days, state)
		VALUES ($1, $2, $3, $4, 0, 0, 'active')`, effective, fxValue, testChargeK, testChargeFloor)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM managed_agent_pricing WHERE effective_from = $1`, effective)
	})
}

// meteredAgentForTest returns an agent that is metered since an hour ago.
func meteredAgentForTest(t *testing.T, name string) string {
	t.Helper()
	agentID := createHandlerTestAgent(t, name, nil)
	insertManagedRowForTest(t, agentID, handlerTestRuntimeID(t), 0)
	dbfx.Exec(t, `UPDATE managed_agent SET billing_mode = 'metered', metered_from = now() - interval '1 hour'
		WHERE agent_id = $1`, agentID)
	return agentID
}

// terminalTaskForTest creates a task that ended now with the given status. When
// costTicks is non-nil it also writes one usage row with that provider cost; a
// nil cost writes a usage row without one.
func terminalTaskForTest(t *testing.T, agentID, status string, costTicks *int64) string {
	t.Helper()
	taskID := dbfx.Task(t, agentID, testutil.Cols{"runtime_id": handlerTestRuntimeID(t)})
	dbfx.Exec(t, `UPDATE agent_task_queue SET status = $2, completed_at = now(), created_at = now() WHERE id = $1`, taskID, status)
	var cost any
	if costTicks != nil {
		cost = *costTicks
	}
	dbfx.Exec(t, `INSERT INTO task_usage (task_id, provider, model, input_tokens, output_tokens, cost_usd_ticks)
		VALUES ($1, 'test-provider', 'test-model-1', 1, 1, $2)`, taskID, cost)
	t.Cleanup(func() {
		testPool.Exec(context.Background(), `DELETE FROM managed_agent_task_charge WHERE task_id = $1`, taskID)
	})
	return taskID
}

// chargeForTest reads the charge row of taskID. count is the number of rows.
func chargeForTest(t *testing.T, taskID string) (count int, cVND, rated int64, outcome string) {
	t.Helper()
	dbfx.QueryRow(t, `SELECT count(*) FROM managed_agent_task_charge WHERE task_id = $1`, taskID).Scan(&count)
	if count == 1 {
		dbfx.QueryRow(t, `SELECT c_vnd, rated_vnd, outcome FROM managed_agent_task_charge WHERE task_id = $1`, taskID).
			Scan(&cVND, &rated, &outcome)
	}
	return count, cVND, rated, outcome
}

// TestManagedChargeRecordsOnceForSucceededTask: a succeeded metered task gets one
// charge row with the cost in VND and the floor applied. A second pass adds none.
func TestManagedChargeRecordsOnceForSucceededTask(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	setMeteringFlagForTest(t, true)
	insertPricingForTest(t, 48*time.Hour, ptrInt(testChargeFX))
	agentID := meteredAgentForTest(t, "managed-charge-ok")
	cost := testChargeOneUSD
	taskID := terminalTaskForTest(t, agentID, "completed", &cost)

	if _, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 500); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	count, cVND, rated, outcome := chargeForTest(t, taskID)
	// One USD at 2 VND is 2 VND of model cost. The rated amount is the floor (5),
	// because the multiplier of 1 gives only 2.
	if count != 1 || cVND != 2 || rated != testChargeFloor || outcome != "succeeded" {
		t.Fatalf("charge = count %d, c_vnd %d, rated %d, outcome %s; want 1, 2, %d, succeeded",
			count, cVND, rated, outcome, testChargeFloor)
	}

	res, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 500)
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if count, _, _, _ := chargeForTest(t, taskID); count != 1 {
		t.Fatalf("second pass wrote a second row (count %d)", count)
	}
	if res.Recorded != 0 {
		t.Fatalf("second pass Recorded = %d, want 0", res.Recorded)
	}
}

// TestManagedChargeFailedTaskKeepsCostAndRatesZero: a failed task keeps its model
// cost and is rated zero.
func TestManagedChargeFailedTaskKeepsCostAndRatesZero(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	setMeteringFlagForTest(t, true)
	insertPricingForTest(t, 48*time.Hour, ptrInt(testChargeFX))
	agentID := meteredAgentForTest(t, "managed-charge-failed")
	cost := testChargeOneUSD
	taskID := terminalTaskForTest(t, agentID, "failed", &cost)

	if _, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 500); err != nil {
		t.Fatalf("pass: %v", err)
	}
	count, cVND, rated, outcome := chargeForTest(t, taskID)
	if count != 1 || cVND != 2 || rated != 0 || outcome != "failed" {
		t.Fatalf("charge = count %d, c_vnd %d, rated %d, outcome %s; want 1, 2, 0, failed",
			count, cVND, rated, outcome)
	}
}

// TestManagedChargeSkipsFreeAgentAndUnpricedUsage: a task of a free agent gets no
// charge, and a task whose usage has no provider cost is not charged on a guess.
func TestManagedChargeSkipsFreeAgentAndUnpricedUsage(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	setMeteringFlagForTest(t, true)
	insertPricingForTest(t, 48*time.Hour, ptrInt(testChargeFX))

	freeAgent := createHandlerTestAgent(t, "managed-charge-free", nil)
	insertManagedRowForTest(t, freeAgent, handlerTestRuntimeID(t), 100)
	freeTask := terminalTaskForTest(t, freeAgent, "completed", nil)

	meteredAgent := meteredAgentForTest(t, "managed-charge-unpriced")
	unpricedTask := terminalTaskForTest(t, meteredAgent, "completed", nil)

	res, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 500)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	if count, _, _, _ := chargeForTest(t, freeTask); count != 0 {
		t.Fatalf("free agent task was charged")
	}
	if count, _, _, _ := chargeForTest(t, unpricedTask); count != 0 {
		t.Fatalf("task with unpriced usage was charged")
	}
	if res.Unpriced < 1 {
		t.Fatalf("Unpriced = %d, want at least 1", res.Unpriced)
	}
}

// TestManagedChargeBacklogDoesNotStarvePricedTasks: an older task whose usage has
// no provider cost must not use up the batch and keep a newer priced task out of
// the pass. With a batch of one, the priced task is still charged.
func TestManagedChargeBacklogDoesNotStarvePricedTasks(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	setMeteringFlagForTest(t, true)
	insertPricingForTest(t, 48*time.Hour, ptrInt(testChargeFX))
	agentID := meteredAgentForTest(t, "managed-charge-backlog")
	unpricedTask := terminalTaskForTest(t, agentID, "completed", nil)
	cost := testChargeOneUSD
	pricedTask := terminalTaskForTest(t, agentID, "completed", &cost)

	res, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 1)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	if count, _, _, _ := chargeForTest(t, pricedTask); count != 1 {
		t.Fatalf("priced task charged %d times in a batch of one, want 1 (res %+v)", count, res)
	}
	if count, _, _, _ := chargeForTest(t, unpricedTask); count != 0 {
		t.Fatalf("task with unpriced usage was charged")
	}
}

// TestManagedChargeOffWhenFlagIsOff: with managed_agents_metering off, no charge
// row is written.
func TestManagedChargeOffWhenFlagIsOff(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	setMeteringFlagForTest(t, false)
	insertPricingForTest(t, 48*time.Hour, ptrInt(testChargeFX))
	agentID := meteredAgentForTest(t, "managed-charge-flag-off")
	cost := testChargeOneUSD
	taskID := terminalTaskForTest(t, agentID, "completed", &cost)

	res, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 500)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	if count, _, _, _ := chargeForTest(t, taskID); count != 0 {
		t.Fatalf("flag off wrote a charge")
	}
	if res.Recorded != 0 {
		t.Fatalf("Recorded = %d with the flag off", res.Recorded)
	}
}

// TestManagedChargeSkipsIncompletePricing: a pricing row in force with an unset
// FX value blocks the charge. Nothing is charged at zero.
func TestManagedChargeSkipsIncompletePricing(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	setMeteringFlagForTest(t, true)
	insertPricingForTest(t, 48*time.Hour, ptrInt(testChargeFX))
	insertPricingForTest(t, 24*time.Hour, nil)
	agentID := meteredAgentForTest(t, "managed-charge-incomplete")
	cost := testChargeOneUSD
	taskID := terminalTaskForTest(t, agentID, "completed", &cost)

	res, err := testHandler.TaskService.RecordManagedTaskCharges(context.Background(), 500)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	if count, _, _, _ := chargeForTest(t, taskID); count != 0 {
		t.Fatalf("incomplete pricing wrote a charge")
	}
	if res.MissingPricing < 1 {
		t.Fatalf("MissingPricing = %d, want at least 1", res.MissingPricing)
	}
}

func ptrInt(v int) *int { return &v }
