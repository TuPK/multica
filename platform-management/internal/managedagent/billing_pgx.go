package managedagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// PgxBilling is the BillingStore over Postgres.
type PgxBilling struct{ pool Pool }

// NewPgxBilling returns a BillingStore over pool.
func NewPgxBilling(pool Pool) *PgxBilling { return &PgxBilling{pool: pool} }

// InBillingTx implements BillingStore. The transaction commits when fn returns nil.
func (p *PgxBilling) InBillingTx(ctx context.Context, fn func(BillingTx) error) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(pgxBillingTx{pgxTx{tx: tx}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// pgxBillingTx is the BillingTx of one Postgres transaction. It keeps the agent
// reads and writes of pgxTx (Lock, SetFreeTaskCap, SetStatus and the audit row).
type pgxBillingTx struct{ pgxTx }

// ListAgents implements BillingTx.
func (t pgxBillingTx) ListAgents(ctx context.Context) ([]Agent, error) {
	rows, err := db.New(t.tx).ListManagedAgents(ctx, pgtype.UUID{})
	if err != nil {
		return nil, fmt.Errorf("list managed agents: %w", err)
	}
	out := make([]Agent, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAgent(r.AgentID, r.WorkspaceID, r.WorkspaceName, r.RuntimeID, r.BillingMode, r.Status, r.FreeTaskCap, r.MeteredFrom, r.CreatedAt))
	}
	return out, nil
}

// ListPricing implements BillingTx.
func (t pgxBillingTx) ListPricing(ctx context.Context) ([]Pricing, error) {
	rows, err := db.New(t.tx).ListManagedAgentPricing(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pricing: %w", err)
	}
	out := make([]Pricing, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPricing(r.ID, r.EffectiveFrom, r.FxVndPerUsd, r.K, r.FloorVnd, r.MonthlyFeeVnd, r.NoticeDays, r.CreatedAt))
	}
	return out, nil
}

// InsertPricing implements BillingTx.
func (t pgxBillingTx) InsertPricing(ctx context.Context, p Pricing) (Pricing, bool, error) {
	fx, err := numericParam(p.FxVNDPerUSD)
	if err != nil {
		return Pricing{}, false, err
	}
	k, err := numericParam(p.K)
	if err != nil {
		return Pricing{}, false, err
	}
	r, err := db.New(t.tx).InsertManagedAgentPricing(ctx, db.InsertManagedAgentPricingParams{
		EffectiveFrom: pgtype.Timestamptz{Time: p.EffectiveFrom, Valid: true},
		FxVndPerUsd:   fx,
		K:             k,
		FloorVnd:      int8Param(p.FloorVND),
		MonthlyFeeVnd: int8Param(p.MonthlyFeeVND),
		NoticeDays:    int4Param(p.NoticeDays),
		State:         p.State,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Pricing{}, false, nil
	}
	if err != nil {
		return Pricing{}, false, fmt.Errorf("insert pricing: %w", err)
	}
	return toPricing(r.ID, r.EffectiveFrom, r.FxVndPerUsd, r.K, r.FloorVnd, r.MonthlyFeeVnd, r.NoticeDays, r.CreatedAt), true, nil
}

// PricingAt implements BillingTx.
func (t pgxBillingTx) PricingAt(ctx context.Context, at time.Time) (Pricing, bool, error) {
	r, err := db.New(t.tx).GetManagedAgentPricingAt(ctx, pgtype.Timestamptz{Time: at, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return Pricing{}, false, nil
	}
	if err != nil {
		return Pricing{}, false, fmt.Errorf("read pricing in force: %w", err)
	}
	return toPricing(r.ID, r.EffectiveFrom, r.FxVndPerUsd, r.K, r.FloorVnd, r.MonthlyFeeVnd, r.NoticeDays, r.CreatedAt), true, nil
}

// ClaimMeteringNotice implements BillingTx.
func (t pgxBillingTx) ClaimMeteringNotice(ctx context.Context, agentID string) (bool, error) {
	id, err := parseUUID(agentID)
	if err != nil {
		return false, ErrNotFound
	}
	n, err := db.New(t.tx).ClaimManagedAgentMeteringNotice(ctx, id)
	if err != nil {
		return false, fmt.Errorf("claim metering notice: %w", err)
	}
	return n == 1, nil
}

// SetMetering implements BillingTx.
func (t pgxBillingTx) SetMetering(ctx context.Context, agentID string, meteredFrom time.Time) error {
	id, err := parseUUID(agentID)
	if err != nil {
		return ErrNotFound
	}
	n, err := db.New(t.tx).SetManagedAgentMetering(ctx, db.SetManagedAgentMeteringParams{
		AgentID: id, MeteredFrom: pgtype.Timestamptz{Time: meteredFrom, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("set metering: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ChargeTotals implements BillingTx.
func (t pgxBillingTx) ChargeTotals(ctx context.Context, agentID, period string) (ChargeTotals, error) {
	id, err := parseUUID(agentID)
	if err != nil {
		return ChargeTotals{}, ErrNotFound
	}
	r, err := db.New(t.tx).SumManagedAgentTaskCharges(ctx, db.SumManagedAgentTaskChargesParams{AgentID: id, Period: period})
	if err != nil {
		return ChargeTotals{}, fmt.Errorf("sum task charges: %w", err)
	}
	return ChargeTotals{Charges: r.Charges, RevenueVND: r.RevenueVnd, ModelCostVND: r.ModelCostVnd}, nil
}

// Snapshot implements BillingTx.
func (t pgxBillingTx) Snapshot(ctx context.Context, agentID, period string) (Snapshot, bool, error) {
	id, err := parseUUID(agentID)
	if err != nil {
		return Snapshot{}, false, nil
	}
	r, err := db.New(t.tx).GetManagedAgentPeriod(ctx, db.GetManagedAgentPeriodParams{AgentID: id, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("read period: %w", err)
	}
	return toSnapshot(r.AgentID, r.WorkspaceID, r.Period, r.Status, r.RevenueVnd, r.ModelCostVnd, r.InfraCostVnd, r.ProfitVnd), true, nil
}

// LockSnapshot implements BillingTx.
func (t pgxBillingTx) LockSnapshot(ctx context.Context, agentID, period string) (Snapshot, bool, error) {
	id, err := parseUUID(agentID)
	if err != nil {
		return Snapshot{}, false, nil
	}
	r, err := db.New(t.tx).GetManagedAgentPeriodForUpdate(ctx, db.GetManagedAgentPeriodForUpdateParams{AgentID: id, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("lock period: %w", err)
	}
	return toSnapshot(r.AgentID, r.WorkspaceID, r.Period, r.Status, r.RevenueVnd, r.ModelCostVnd, r.InfraCostVnd, r.ProfitVnd), true, nil
}

// UpsertOpenInfra implements BillingTx.
func (t pgxBillingTx) UpsertOpenInfra(ctx context.Context, agentID, workspaceID, period string, infra int64) (bool, error) {
	agent, err := parseUUID(agentID)
	if err != nil {
		return false, ErrNotFound
	}
	ws, err := parseUUID(workspaceID)
	if err != nil {
		return false, err
	}
	n, err := db.New(t.tx).UpsertManagedAgentPeriodInfra(ctx, db.UpsertManagedAgentPeriodInfraParams{
		AgentID: agent, WorkspaceID: ws, Period: period, InfraCostVnd: infra,
	})
	if err != nil {
		return false, fmt.Errorf("store infra cost: %w", err)
	}
	return n == 1, nil
}

// CloseSnapshot implements BillingTx.
func (t pgxBillingTx) CloseSnapshot(ctx context.Context, s Snapshot) (bool, error) {
	agent, err := parseUUID(s.AgentID)
	if err != nil {
		return false, ErrNotFound
	}
	ws, err := parseUUID(s.WorkspaceID)
	if err != nil {
		return false, err
	}
	n, err := db.New(t.tx).CloseManagedAgentPeriod(ctx, db.CloseManagedAgentPeriodParams{
		AgentID: agent, WorkspaceID: ws, Period: s.Period, RevenueVnd: s.RevenueVND,
		ModelCostVnd: s.ModelCostVND, InfraCostVnd: int8Param(s.InfraCostVND), ProfitVnd: int8Param(s.ProfitVND),
	})
	if err != nil {
		return false, fmt.Errorf("close period: %w", err)
	}
	return n == 1, nil
}

// PlanTerms implements BillingTx.
func (t pgxBillingTx) PlanTerms(ctx context.Context, workspaceID string) (PlanTerms, bool, error) {
	ws, err := parseUUID(workspaceID)
	if err != nil {
		return PlanTerms{}, false, err
	}
	r, err := db.New(t.tx).GetUsageTerms(ctx, ws)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlanTerms{}, false, nil
	}
	if err != nil {
		return PlanTerms{}, false, fmt.Errorf("read plan: %w", err)
	}
	return PlanTerms{PlanKey: r.PlanKey, Currency: r.Currency}, true, nil
}

// InsertUsageLine implements BillingTx. The line is one charge with quantity 1 at
// the revenue, so the net amount is the revenue and no discount applies.
func (t pgxBillingTx) InsertUsageLine(ctx context.Context, line UsageLine) error {
	ws, err := parseUUID(line.WorkspaceID)
	if err != nil {
		return err
	}
	n, err := db.New(t.tx).InsertUsageCharge(ctx, db.InsertUsageChargeParams{
		WorkspaceID: ws, Day: pgtype.Date{Time: line.Day, Valid: true}, Meter: line.Meter,
		Quantity: 1, PlanKey: line.PlanKey, UnitPrice: line.Amount, Per: 1, DiscountPct: 0,
		NetAmount: line.Amount, Note: "",
	})
	if err != nil {
		return fmt.Errorf("write usage line: %w", err)
	}
	if n != 1 {
		return errors.New("usage line exists already for this day and meter")
	}
	return nil
}

// toPricing converts a pricing row. The state is set by the caller.
func toPricing(id pgtype.UUID, effectiveFrom pgtype.Timestamptz, fx, k pgtype.Numeric, floor, monthly pgtype.Int8, notice pgtype.Int4, createdAt pgtype.Timestamptz) Pricing {
	p := Pricing{
		ID: uuidText(id), EffectiveFrom: effectiveFrom.Time.UTC(), FxVNDPerUSD: numericText(fx), K: numericText(k),
		CreatedAt: createdAt.Time,
	}
	if floor.Valid {
		v := floor.Int64
		p.FloorVND = &v
	}
	if monthly.Valid {
		v := monthly.Int64
		p.MonthlyFeeVND = &v
	}
	if notice.Valid {
		v := int64(notice.Int32)
		p.NoticeDays = &v
	}
	return p
}

// toSnapshot converts a period row.
func toSnapshot(agentID, workspaceID pgtype.UUID, period, status string, revenue, model int64, infra, profit pgtype.Int8) Snapshot {
	s := Snapshot{
		AgentID: uuidText(agentID), WorkspaceID: uuidText(workspaceID), Period: period, Status: status,
		RevenueVND: revenue, ModelCostVND: model,
	}
	if v := int8Value(infra); v != nil {
		s.InfraCostVND = v
	}
	if v := int8Value(profit); v != nil {
		s.ProfitVND = v
	}
	return s
}

// numericParam converts a decimal text to a numeric value. A nil text is NULL.
func numericParam(s *string) (pgtype.Numeric, error) {
	var n pgtype.Numeric
	if s == nil {
		return n, nil
	}
	if err := n.Scan(*s); err != nil {
		return pgtype.Numeric{}, fmt.Errorf("decimal %q: %w", *s, err)
	}
	return n, nil
}

// numericText returns the exact text of a numeric value without trailing zeros, or
// nil for NULL.
func numericText(n pgtype.Numeric) *string {
	if !n.Valid || n.Int == nil {
		return nil
	}
	digits := n.Int.String()
	var s string
	if n.Exp >= 0 {
		s = digits + strings.Repeat("0", int(n.Exp))
	} else {
		places := int(-n.Exp)
		if len(digits) <= places {
			digits = strings.Repeat("0", places-len(digits)+1) + digits
		}
		whole, frac := digits[:len(digits)-places], digits[len(digits)-places:]
		frac = strings.TrimRight(frac, "0")
		s = whole
		if frac != "" {
			s += "." + frac
		}
	}
	return &s
}

func int8Param(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func int8Value(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Int64
	return &x
}

// int4Param converts a notice day count, which the validation keeps within int32.
func int4Param(v *int64) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}
