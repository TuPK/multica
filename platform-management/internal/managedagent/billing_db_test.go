package managedagent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/lifecycle"
)

// Database tests of the Phase 2 billing rules. They are skipped unless
// PLATFORM_TEST_DATABASE_URL names a *_test database. Every workspace, agent, plan,
// user, pricing row, charge, period row and audit row a test creates is removed in
// its cleanup. Test values only: a charge of 5 is not a price.

// fakeMail counts the notices sent and can refuse the next sends.
type fakeMail struct {
	mu       sync.Mutex
	attempts int
	sent     []string
	failNext int
}

func (m *fakeMail) SendMeteringNotice(_ context.Context, to string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attempts++
	if m.failNext > 0 {
		m.failNext--
		return errors.New("the provider refused the message")
	}
	m.sent = append(m.sent, to)
	return nil
}

// billingEnv is one workspace with one managed row, and the service over the real
// database with a fixed clock.
type billingEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	f    dbFixture
	svc  *Service
	mail *fakeMail
	now  time.Time
}

// newBillingEnv creates the fixture. Its cleanup runs before the fixture's, so the
// rows that reference the workspace go first. pricing lists the effective dates of
// the pricing rows the test creates, which are removed too.
func newBillingEnv(t *testing.T, now time.Time, pricing ...time.Time) *billingEnv {
	t.Helper()
	f := newDBFixture(t)
	e := &billingEnv{t: t, pool: f.pool, f: f, mail: &fakeMail{}, now: now}
	e.svc = New(Deps{
		Store: f.store, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Billing: NewPgxBilling(f.pool), Mail: e.mail, Contacts: lifecycle.NewPgxStore(f.pool),
		Now: func() time.Time { return e.now },
	})
	t.Cleanup(func() {
		c := context.Background()
		f.pool.Exec(c, `DELETE FROM audit_event WHERE target_id = $1`, f.agentID)
		f.pool.Exec(c, `DELETE FROM managed_agent_task_charge WHERE agent_id = $1`, f.agentID)
		f.pool.Exec(c, `DELETE FROM managed_agent_period WHERE agent_id = $1`, f.agentID)
		f.pool.Exec(c, `DELETE FROM usage_charge WHERE workspace_id = $1`, f.workspaceID)
		f.pool.Exec(c, `DELETE FROM workspace_subscription WHERE workspace_id = $1`, f.workspaceID)
		f.pool.Exec(c, `DELETE FROM member WHERE workspace_id = $1`, f.workspaceID)
		f.pool.Exec(c, `DELETE FROM "user" WHERE email LIKE '%@billing-test.example.test'`)
		for _, d := range pricing {
			f.pool.Exec(c, `DELETE FROM managed_agent_pricing WHERE effective_from = $1`, d)
		}
	})
	return e
}

// plan creates a plan with the currency and gives the workspace a subscription on it.
func (e *billingEnv) plan(currency string) string {
	e.t.Helper()
	key := "billing-test-" + e.f.workspaceID[:8] + "-" + currency
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO plan (key, name, currency, billing_model) VALUES ($1, 'Test plan', $2, 'usage')`, key, currency); err != nil {
		e.t.Fatalf("create plan: %v", err)
	}
	e.t.Cleanup(func() {
		e.pool.Exec(context.Background(), `DELETE FROM plan WHERE key = $1`, key)
	})
	if _, err := e.pool.Exec(ctx, `INSERT INTO workspace_subscription (workspace_id, plan_key, status) VALUES ($1, $2, 'active')`, e.f.workspaceID, key); err != nil {
		e.t.Fatalf("create subscription: %v", err)
	}
	return key
}

// owner gives the workspace one owner with a plain address.
func (e *billingEnv) owner(email string) {
	e.t.Helper()
	ctx := context.Background()
	var userID string
	if err := e.pool.QueryRow(ctx, `INSERT INTO "user" (name, email) VALUES ('Test owner', $1) RETURNING id::text`, email).Scan(&userID); err != nil {
		e.t.Fatalf("create user: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, e.f.workspaceID, userID); err != nil {
		e.t.Fatalf("create member: %v", err)
	}
}

// charge writes one task charge of the agent in the period: the rated amount and the
// model cost, both test values.
func (e *billingEnv) charge(period string, rated, cost int64) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), `
		INSERT INTO managed_agent_task_charge (task_id, workspace_id, agent_id, period, c_usd_ticks, c_vnd, rated_vnd, outcome)
		VALUES (gen_random_uuid(), $1, $2, $3, 0, $4, $5, 'succeeded')`,
		e.f.workspaceID, e.f.agentID, period, cost, rated); err != nil {
		e.t.Fatalf("write task charge: %v", err)
	}
}

// meter makes the agent metered from the instant given, as a switch would.
func (e *billingEnv) meter(from time.Time) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(),
		`UPDATE managed_agent SET billing_mode = 'metered', metered_from = $2 WHERE agent_id = $1`, e.f.agentID, from); err != nil {
		e.t.Fatalf("meter agent: %v", err)
	}
}

// period returns the period row of the agent, and whether it exists.
func (e *billingEnv) periodRow(period string) (status string, revenue, model int64, infra, profit *int64, found bool) {
	e.t.Helper()
	err := e.pool.QueryRow(context.Background(), `
		SELECT status, revenue_vnd, model_cost_vnd, infra_cost_vnd, profit_vnd
		FROM managed_agent_period WHERE agent_id = $1 AND period = $2`, e.f.agentID, period).
		Scan(&status, &revenue, &model, &infra, &profit)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, 0, nil, nil, false
	}
	if err != nil {
		e.t.Fatalf("read period row: %v", err)
	}
	return status, revenue, model, infra, profit, true
}

// usageLines returns the usage lines of the agent's meter: how many, their total, and
// the plan key of the last one.
func (e *billingEnv) usageLines(period string) (count int, total int64, planKey string) {
	e.t.Helper()
	day := period + "-01"
	err := e.pool.QueryRow(context.Background(), `
		SELECT count(*)::int, COALESCE(sum(net_amount), 0)::bigint, COALESCE(max(plan_key), '')
		FROM usage_charge WHERE workspace_id = $1 AND meter = $2 AND day = $3::date`,
		e.f.workspaceID, usageMeter(e.f.agentID), day).Scan(&count, &total, &planKey)
	if err != nil {
		e.t.Fatalf("read usage lines: %v", err)
	}
	return count, total, planKey
}

func (e *billingEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(),
		`SELECT count(*)::int FROM audit_event WHERE action = $1 AND target_id = $2`, action, e.f.agentID).Scan(&n); err != nil {
		e.t.Fatalf("read audit rows: %v", err)
	}
	return n
}

func (e *billingEnv) periodOf(name string) Period {
	e.t.Helper()
	p, err := ParsePeriod(name)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *billingEnv) pricingRow(effective time.Time, fx, k *string, floor, fee, notice *int64) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), `
		INSERT INTO managed_agent_pricing (effective_from, fx_vnd_per_usd, k, floor_vnd, monthly_fee_vnd, notice_days, state)
		VALUES ($1, $2::numeric, $3::numeric, $4, $5, $6, 'active')`,
		effective, fx, k, floor, fee, notice); err != nil {
		e.t.Fatalf("write pricing row: %v", err)
	}
}

// The period used by most tests. Its instants are far in the past, so the test
// rows never meet real data.
const testPeriod = "2001-03"

func TestCloseTwiceWritesOneSnapshotAndOneUsageLine(t *testing.T) {
	e := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC))
	planKey := e.plan("vnd")
	e.charge(testPeriod, 5, 2)
	e.charge(testPeriod, 7, 3)

	n, err := e.svc.ClosePeriod(context.Background(), svcActor, e.periodOf(testPeriod))
	if err != nil || n != 1 {
		t.Fatalf("first close = %d, %v; want 1", n, err)
	}
	status, revenue, model, infra, profit, found := e.periodRow(testPeriod)
	if !found || status != StatusClosed || revenue != 12 || model != 5 || infra != nil || profit != nil {
		t.Fatalf("snapshot = %v %d %d %v %v %v", status, revenue, model, infra, profit, found)
	}
	if count, total, plan := e.usageLines(testPeriod); count != 1 || total != 12 || plan != planKey {
		t.Fatalf("usage lines = %d, total %d, plan %q; want one line of 12 on %q", count, total, plan, planKey)
	}

	n, err = e.svc.ClosePeriod(context.Background(), svcActor, e.periodOf(testPeriod))
	if err != nil || n != 0 {
		t.Fatalf("second close = %d, %v; want 0", n, err)
	}
	status2, revenue2, model2, _, _, _ := e.periodRow(testPeriod)
	if status2 != status || revenue2 != revenue || model2 != model {
		t.Errorf("the second close changed the snapshot: %v %d %d", status2, revenue2, model2)
	}
	if count, _, _ := e.usageLines(testPeriod); count != 1 {
		t.Errorf("usage lines after the second close = %d, want 1", count)
	}
	if got := e.auditCount(audit.ActionManagedAgentPeriodClosed); got != 1 {
		t.Errorf("period_closed audit rows = %d, want 1", got)
	}
}

// A pricing row that takes effect before the period changes an open report of the
// period, but never a closed snapshot.
func TestPricingChangeAfterCloseDoesNotChangeTheSnapshot(t *testing.T) {
	first := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	second := time.Date(2001, 2, 1, 0, 0, 0, 0, time.UTC)
	e := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC), first, second)
	e.plan("vnd")
	e.pricingRow(first, nil, nil, nil, ptrInt(1), nil)
	e.meter(time.Date(2001, 2, 15, 0, 0, 0, 0, time.UTC))
	e.charge(testPeriod, 5, 2)

	if _, err := e.svc.ClosePeriod(context.Background(), svcActor, e.periodOf(testPeriod)); err != nil {
		t.Fatalf("close: %v", err)
	}
	_, revenue, _, _, _, _ := e.periodRow(testPeriod)
	if revenue != 6 {
		t.Fatalf("closed revenue = %d, want 5 charged plus the fee of 1", revenue)
	}

	// A later row takes effect before the period, and its fee is the one an open report
	// of the same month would now use.
	e.pricingRow(second, nil, nil, nil, ptrInt(100), nil)
	rows, err := e.svc.Margin(context.Background(), e.periodOf(testPeriod))
	if err != nil {
		t.Fatalf("margin: %v", err)
	}
	if rows[0].Status != StatusClosed || rows[0].RevenueVND != 6 {
		t.Fatalf("closed row after the pricing change = %+v", rows[0])
	}
	if n, err := e.svc.ClosePeriod(context.Background(), svcActor, e.periodOf(testPeriod)); err != nil || n != 0 {
		t.Fatalf("second close = %d, %v", n, err)
	}
	_, revenue, _, _, _, _ = e.periodRow(testPeriod)
	if revenue != 6 {
		t.Errorf("snapshot revenue after the pricing change = %d, want 6", revenue)
	}

	// The same month, were it still open, would charge the new fee.
	next := e.periodOf("2001-04")
	openRows, err := e.svc.Margin(context.Background(), next)
	if err != nil {
		t.Fatalf("margin of the next month: %v", err)
	}
	if row := findRow(t, openRows, e.f.agentID); row.Status != StatusOpen || row.RevenueVND != 100 {
		t.Errorf("open row of the next month = %+v, want the new fee of 100", row)
	}
}

func TestInfraCanBeTypedWhileOpenAndIsRefusedWhenClosed(t *testing.T) {
	e := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC))
	e.plan("vnd")
	e.charge(testPeriod, 12, 5)
	ctx := context.Background()

	row, err := e.svc.SetInfra(ctx, e.periodOf(testPeriod), e.f.agentID, 1)
	if err != nil {
		t.Fatalf("infra while open: %v", err)
	}
	if row.Status != StatusOpen || row.InfraCostVND == nil || *row.InfraCostVND != 1 || row.ProfitVND == nil || *row.ProfitVND != 6 ||
		row.Margin == nil || *row.Margin != 0.5 {
		t.Fatalf("open row after infra = %+v", row)
	}

	// The typed infra cost is kept by the close, and profit and margin come from it.
	if _, err := e.svc.ClosePeriod(ctx, svcActor, e.periodOf(testPeriod)); err != nil {
		t.Fatalf("close: %v", err)
	}
	_, _, _, infra, profit, _ := e.periodRow(testPeriod)
	if infra == nil || *infra != 1 || profit == nil || *profit != 6 {
		t.Fatalf("snapshot infra %v profit %v, want 1 and 6", infra, profit)
	}

	_, err = e.svc.SetInfra(ctx, e.periodOf(testPeriod), e.f.agentID, 9)
	var me *Error
	if !errors.As(err, &me) || me.Code != CodePeriodClosed || me.Status != 409 {
		t.Fatalf("infra after close = %v, want 409 period_closed", err)
	}
	_, _, _, infra, _, _ = e.periodRow(testPeriod)
	if infra == nil || *infra != 1 {
		t.Errorf("a refused infra write changed the snapshot: %v", infra)
	}
}

func TestOpenReportShowsNullProfitUntilInfraIsTyped(t *testing.T) {
	e := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC))
	e.plan("vnd")
	e.charge(testPeriod, 12, 5)
	ctx := context.Background()

	rows, err := e.svc.Margin(ctx, e.periodOf(testPeriod))
	if err != nil {
		t.Fatalf("margin: %v", err)
	}
	row := findRow(t, rows, e.f.agentID)
	if row.Status != StatusOpen || row.RevenueVND != 12 || row.ModelCostVND != 5 ||
		row.InfraCostVND != nil || row.ProfitVND != nil || row.Margin != nil {
		t.Fatalf("open row before infra = %+v", row)
	}

	if _, err := e.svc.SetInfra(ctx, e.periodOf(testPeriod), e.f.agentID, 1); err != nil {
		t.Fatal(err)
	}
	rows, err = e.svc.Margin(ctx, e.periodOf(testPeriod))
	if err != nil {
		t.Fatal(err)
	}
	row = findRow(t, rows, e.f.agentID)
	if row.ProfitVND == nil || *row.ProfitVND != 6 || row.Margin == nil || *row.Margin != 0.5 {
		t.Fatalf("open row after infra = %+v", row)
	}
}

// An agent with no charges and no metering reads as zeros, and writes no snapshot.
func TestAgentWithNothingInThePeriodReadsZero(t *testing.T) {
	e := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC))
	e.plan("vnd")
	ctx := context.Background()
	rows, err := e.svc.Margin(ctx, e.periodOf(testPeriod))
	if err != nil {
		t.Fatal(err)
	}
	row := findRow(t, rows, e.f.agentID)
	if row.Status != StatusOpen || row.RevenueVND != 0 || row.ModelCostVND != 0 || row.Margin != nil {
		t.Errorf("empty row = %+v", row)
	}
	if n, err := e.svc.ClosePeriod(ctx, svcActor, e.periodOf(testPeriod)); err != nil || n != 0 {
		t.Fatalf("close of an empty period = %d, %v; want 0", n, err)
	}
	if _, _, _, _, _, found := e.periodRow(testPeriod); found {
		t.Error("an empty period wrote a snapshot")
	}
}

// Revenue with no subscription, or on a plan in another currency, has no usage invoice
// to go on. The close refuses it, and writes neither the snapshot nor the line.
func TestCloseRefusesRevenueWithoutAUsableSubscription(t *testing.T) {
	e := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC))
	e.charge(testPeriod, 12, 5)
	_, err := e.svc.ClosePeriod(context.Background(), svcActor, e.periodOf(testPeriod))
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeUsageLineBlocked || me.Status != 409 {
		t.Fatalf("close without a subscription = %v, want 409 usage_line_blocked", err)
	}
	if _, _, _, _, _, found := e.periodRow(testPeriod); found {
		t.Error("a refused close wrote a snapshot")
	}

	other := newBillingEnv(t, time.Date(2001, 4, 2, 0, 0, 0, 0, time.UTC))
	other.plan("usd")
	other.charge(testPeriod, 12, 5)
	_, err = other.svc.ClosePeriod(context.Background(), svcActor, other.periodOf(testPeriod))
	if !errors.As(err, &me) || me.Code != CodeUsageLineBlocked {
		t.Fatalf("close on a plan in another currency = %v, want usage_line_blocked", err)
	}
	if _, _, _, _, _, found := other.periodRow(testPeriod); found {
		t.Error("a refused close on another currency wrote a snapshot")
	}
}

// The first switch claims the notice, sends it once and turns metering on. A second
// switch is refused as already metered and sends nothing.
func TestMeteringSendsOneNoticeAndASecondSwitchSendsNone(t *testing.T) {
	now := time.Date(1999, 7, 1, 0, 0, 0, 0, time.UTC)
	effective := time.Date(1999, 6, 1, 0, 0, 0, 0, time.UTC)
	e := newBillingEnv(t, now, effective)
	e.owner("owner@billing-test.example.test")
	e.owner("admin@billing-test.example.test")
	e.pricingRow(effective, strPtr("1.5"), strPtr("2"), ptrInt(1), ptrInt(2), ptrInt(3))
	ctx := context.Background()

	row, err := e.svc.SwitchToMetering(ctx, svcActor, e.f.agentID)
	if err != nil {
		t.Fatalf("first switch: %v", err)
	}
	if row.BillingMode != BillingMetered || row.MeteredFrom == nil || !row.MeteredFrom.Equal(now.AddDate(0, 0, 3)) {
		t.Fatalf("row after the switch = %+v, want metered from now plus 3 days", row)
	}
	if len(e.mail.sent) != 2 || e.mail.attempts != 2 {
		t.Fatalf("notices = %d sent of %d attempts, want one to each owner and admin", len(e.mail.sent), e.mail.attempts)
	}

	_, err = e.svc.SwitchToMetering(ctx, svcActor, e.f.agentID)
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeAlreadyMetered || me.Status != 409 {
		t.Fatalf("second switch = %v, want 409 already_metered", err)
	}
	if e.mail.attempts != 2 {
		t.Errorf("notice attempts after a second switch = %d, want 2", e.mail.attempts)
	}
	if got := e.auditCount(audit.ActionManagedAgentMeteringScheduled); got != 1 {
		t.Errorf("metering_scheduled rows = %d, want 1", got)
	}
}

// A send that fails rolls back the claim and the switch together. The refusal is
// 502 notice_not_sent, and the retry sends again.
func TestFailedNoticeReleasesTheClaimAndARetrySendsAgain(t *testing.T) {
	now := time.Date(1999, 7, 1, 0, 0, 0, 0, time.UTC)
	effective := time.Date(1999, 6, 1, 0, 0, 0, 0, time.UTC)
	e := newBillingEnv(t, now, effective)
	e.owner("owner@billing-test.example.test")
	e.pricingRow(effective, strPtr("1.5"), strPtr("2"), ptrInt(1), ptrInt(2), ptrInt(3))
	ctx := context.Background()
	e.mail.failNext = 1

	_, err := e.svc.SwitchToMetering(ctx, svcActor, e.f.agentID)
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeNoticeNotSent || me.Status != 502 {
		t.Fatalf("switch with a failed send = %v, want 502 notice_not_sent", err)
	}
	var mode string
	var claimed *time.Time
	if err := e.pool.QueryRow(ctx, `SELECT billing_mode, metered_notice_sent_at FROM managed_agent WHERE agent_id = $1`,
		e.f.agentID).Scan(&mode, &claimed); err != nil {
		t.Fatal(err)
	}
	if mode != "free" || claimed != nil {
		t.Fatalf("after a failed send: billing_mode %q, notice claimed %v; want free and no claim", mode, claimed)
	}

	row, err := e.svc.SwitchToMetering(ctx, svcActor, e.f.agentID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if row.BillingMode != BillingMetered || len(e.mail.sent) != 1 {
		t.Fatalf("retry: row %+v, notices sent %d; want metered and one notice", row, len(e.mail.sent))
	}
}

func TestMeteringWithoutAnyAddressRefusesBeforeSwitching(t *testing.T) {
	now := time.Date(1999, 7, 1, 0, 0, 0, 0, time.UTC)
	effective := time.Date(1999, 6, 1, 0, 0, 0, 0, time.UTC)
	e := newBillingEnv(t, now, effective)
	e.pricingRow(effective, strPtr("1.5"), strPtr("2"), ptrInt(1), ptrInt(2), ptrInt(3))

	_, err := e.svc.SwitchToMetering(context.Background(), svcActor, e.f.agentID)
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeNoticeNotSent {
		t.Fatalf("switch with no owner = %v, want notice_not_sent", err)
	}
	if e.mail.attempts != 0 {
		t.Errorf("sends = %d, want none", e.mail.attempts)
	}
}

// A null value in the pricing row in force refuses the switch: nothing is sent and
// nothing changes.
func TestMeteringRefusesAPricingRowWithAGap(t *testing.T) {
	now := time.Date(1998, 7, 1, 0, 0, 0, 0, time.UTC)
	effective := time.Date(1998, 6, 1, 0, 0, 0, 0, time.UTC)
	e := newBillingEnv(t, now, effective)
	e.owner("owner@billing-test.example.test")
	e.pricingRow(effective, strPtr("1.5"), strPtr("2"), ptrInt(1), ptrInt(2), nil)

	_, err := e.svc.SwitchToMetering(context.Background(), svcActor, e.f.agentID)
	var me *Error
	if !errors.As(err, &me) || me.Code != CodePricingNotConfigured || me.Status != 409 {
		t.Fatalf("switch with a null notice_days = %v, want 409 pricing_not_configured", err)
	}
	if e.mail.attempts != 0 {
		t.Errorf("a refused switch sent %d notices", e.mail.attempts)
	}
	var mode string
	if err := e.pool.QueryRow(context.Background(), `SELECT billing_mode FROM managed_agent WHERE agent_id = $1`, e.f.agentID).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "free" {
		t.Errorf("billing_mode = %q after a refused switch", mode)
	}
}

func TestPricingRowsAreStoredAndNeverOverwritten(t *testing.T) {
	first := time.Date(1997, 1, 1, 0, 0, 0, 0, time.UTC)
	second := time.Date(1997, 2, 1, 0, 0, 0, 0, time.UTC)
	// A new row may not start in the past, so both rows are created at or before
	// their date, and the clock moves on before the list is read.
	e := newBillingEnv(t, first, first, second)
	ctx := context.Background()

	created, err := e.svc.CreatePricing(ctx, PricingInput{EffectiveFrom: first, FxVNDPerUSD: strPtr("1.50"), K: strPtr("2")})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.FxVNDPerUSD == nil || *created.FxVNDPerUSD != "1.5" || created.FloorVND != nil || created.State != StateActive {
		t.Fatalf("created row = %+v", created)
	}

	_, err = e.svc.CreatePricing(ctx, PricingInput{EffectiveFrom: first, K: strPtr("3")})
	var me *Error
	if !errors.As(err, &me) || me.Code != CodePricingExists || me.Status != 409 {
		t.Fatalf("duplicate effective_from = %v, want 409 pricing_exists", err)
	}

	if _, err := e.svc.CreatePricing(ctx, PricingInput{EffectiveFrom: second, K: strPtr("5")}); err != nil {
		t.Fatal(err)
	}
	e.now = time.Date(1997, 3, 1, 0, 0, 0, 0, time.UTC)
	rows, err := e.svc.ListPricing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var mine []Pricing
	for _, r := range rows {
		if r.EffectiveFrom.Equal(first) || r.EffectiveFrom.Equal(second) {
			mine = append(mine, r)
		}
	}
	if len(mine) != 2 || !mine[0].EffectiveFrom.Equal(second) || *mine[1].K != "2" {
		t.Errorf("list = %+v, want the newest first and the first row unchanged", mine)
	}
	if mine[0].State != StateActive {
		t.Errorf("a row in the past is %q", mine[0].State)
	}
}

// A new pricing row may not start in the past: the refusal is a 400 and no row is
// stored. A row that starts now or later is accepted.
func TestCreatePricingRefusesAPastEffectiveDate(t *testing.T) {
	now := time.Date(1996, 6, 15, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Second)
	e := newBillingEnv(t, now, past, now)
	ctx := context.Background()

	_, err := e.svc.CreatePricing(ctx, PricingInput{EffectiveFrom: past, K: strPtr("2")})
	var me *Error
	if !errors.As(err, &me) || me.Status != 400 || me.Code != CodeInvalidRequest {
		t.Fatalf("a past effective_from = %v, want 400 invalid_request", err)
	}
	var stored int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM managed_agent_pricing WHERE effective_from = $1`, past).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("a refused row left %d rows (%v)", stored, err)
	}
	if _, err := e.svc.CreatePricing(ctx, PricingInput{EffectiveFrom: now, K: strPtr("2")}); err != nil {
		t.Fatalf("effective_from equal to now: %v", err)
	}
}

func findRow(t *testing.T, rows []MarginRow, agentID string) MarginRow {
	t.Helper()
	for _, r := range rows {
		if r.AgentID == agentID {
			return r
		}
	}
	t.Fatalf("no row for the agent in %d rows", len(rows))
	return MarginRow{}
}

func ptrInt(v int64) *int64 { return &v }

func strPtr(s string) *string { return &s }

// An agent with no managed row is 404 for the switch and for the infra cost, and the
// switch writes nothing and sends nothing.
func TestUnknownAgentIsNotFoundAndWritesNothing(t *testing.T) {
	now := time.Date(1996, 7, 1, 0, 0, 0, 0, time.UTC)
	effective := time.Date(1996, 6, 1, 0, 0, 0, 0, time.UTC)
	e := newBillingEnv(t, now, effective)
	e.owner("owner@billing-test.example.test")
	e.pricingRow(effective, strPtr("1.5"), strPtr("2"), ptrInt(1), ptrInt(2), ptrInt(3))
	const unknown = "fefefe00-0000-4000-8000-0000000000aa"
	ctx := context.Background()

	_, err := e.svc.SwitchToMetering(ctx, svcActor, unknown)
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeNotFound || me.Status != 404 {
		t.Fatalf("switch of an unknown agent = %v, want 404 managed_agent_not_found", err)
	}
	if e.mail.attempts != 0 {
		t.Errorf("an unknown agent sent %d notices", e.mail.attempts)
	}

	_, err = e.svc.SetInfra(ctx, e.periodOf(testPeriod), unknown, 1)
	if !errors.As(err, &me) || me.Code != CodeNotFound {
		t.Fatalf("infra of an unknown agent = %v, want 404 managed_agent_not_found", err)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*)::int FROM managed_agent_period WHERE agent_id = $1`, unknown).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("an unknown agent got %d period rows", n)
	}
}

func TestClosingAPeriodThatHasNotEndedIsRefusedAndWritesNothing(t *testing.T) {
	e := newBillingEnv(t, time.Date(2001, 3, 15, 0, 0, 0, 0, time.UTC))
	e.charge(testPeriod, 5, 2)
	ctx := context.Background()

	_, err := e.svc.ClosePeriod(ctx, svcActor, e.periodOf(testPeriod))
	var me *Error
	if !errors.As(err, &me) || me.Code != CodePeriodNotEnded || me.Status != 409 {
		t.Fatalf("close of an open period = %v, want 409 period_not_ended", err)
	}
	var snapshots int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM managed_agent_period WHERE period = $1`, testPeriod).Scan(&snapshots); err != nil {
		t.Fatal(err)
	}
	if snapshots != 0 {
		t.Fatalf("snapshots written for an open period = %d, want 0", snapshots)
	}
}
