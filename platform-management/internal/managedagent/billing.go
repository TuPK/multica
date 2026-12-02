package managedagent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/lifecycle"
	"github.com/TuPK/multica/platform-management/internal/money"
)

// Phase 2 of the platform API: pricing rows, the switch to metering, the profit
// report and the close of a period.

// Error codes of Phase 2. CodeUsageLineBlocked is not in the contract: it refuses a
// close whose revenue has no usage invoice to go on.
const (
	CodeInvalidRequest       = "invalid_request"
	CodePricingExists        = "pricing_exists"
	CodePricingNotConfigured = "pricing_not_configured"
	CodeAlreadyMetered       = "already_metered"
	CodeNoticeNotSent        = "notice_not_sent"
	CodePeriodClosed         = "period_closed"
	CodePeriodNotEnded       = "period_not_ended"
	CodeUsageLineBlocked     = "usage_line_blocked"
)

// BillingMetered is the billing mode of an agent that pays for its tasks.
const BillingMetered = "metered"

// MeteringMailer sends a customer the notice that metering starts on a date.
// *mailer.Mailer is one.
type MeteringMailer interface {
	SendMeteringNotice(ctx context.Context, to string, meteredFrom time.Time) error
}

// Contacts returns the addresses of a workspace's owners and admins.
// *lifecycle.PgxStore is one.
type Contacts interface {
	Contact(ctx context.Context, workspaceID string) (lifecycle.Contact, error)
}

// BillingStore runs the transactions of the billing routes.
type BillingStore interface {
	// InBillingTx runs fn in one transaction. It commits when fn returns nil.
	InBillingTx(ctx context.Context, fn func(BillingTx) error) error
}

// BillingTx is the reads and writes of one billing transaction.
type BillingTx interface {
	audit.Writer
	// Lock returns the managed agent of agentID and locks its row until the
	// transaction ends. ErrNotFound when there is none.
	Lock(ctx context.Context, agentID string) (Agent, error)
	// ListAgents returns every managed agent, newest first.
	ListAgents(ctx context.Context) ([]Agent, error)
	// ListPricing returns the pricing rows, newest effective date first. The state
	// is not set.
	ListPricing(ctx context.Context) ([]Pricing, error)
	// InsertPricing stores a row. It reports false when a row has the same
	// effective_from.
	InsertPricing(ctx context.Context, p Pricing) (Pricing, bool, error)
	// PricingAt returns the row in force at a moment, and false when there is none.
	PricingAt(ctx context.Context, at time.Time) (Pricing, bool, error)
	// ClaimMeteringNotice sets the notice time of an agent that has none. It reports
	// true when the claim was made, which means this call sends the notice.
	ClaimMeteringNotice(ctx context.Context, agentID string) (bool, error)
	// SetMetering sets the billing mode to metered from the instant given.
	SetMetering(ctx context.Context, agentID string, meteredFrom time.Time) error
	// ChargeTotals sums the task charges of an agent in a period.
	ChargeTotals(ctx context.Context, agentID, period string) (ChargeTotals, error)
	// Snapshot returns the period row of an agent, and false when there is none.
	Snapshot(ctx context.Context, agentID, period string) (Snapshot, bool, error)
	// LockSnapshot is Snapshot, and locks the row until the transaction ends.
	LockSnapshot(ctx context.Context, agentID, period string) (Snapshot, bool, error)
	// UpsertOpenInfra stores the infra cost of an open period. It reports false
	// when the period is closed.
	UpsertOpenInfra(ctx context.Context, agentID, workspaceID, period string, infra int64) (bool, error)
	// CloseSnapshot writes the closed values of a period. It reports false when the
	// period is closed already.
	CloseSnapshot(ctx context.Context, s Snapshot) (bool, error)
	// PlanTerms returns the plan key and currency of the workspace's subscription,
	// and false when there is none.
	PlanTerms(ctx context.Context, workspaceID string) (PlanTerms, bool, error)
	// InsertUsageLine writes the charge line of a closed period to the usage
	// invoice path. It fails when a line for the same day and meter exists.
	InsertUsageLine(ctx context.Context, line UsageLine) error
}

// ChargeTotals is the sum of the task charges of an agent in a period.
type ChargeTotals struct {
	Charges      int64
	RevenueVND   int64
	ModelCostVND int64
}

// Snapshot is the period row of an agent. An open row holds only the infra cost
// typed in. A closed row holds the values written at close.
type Snapshot struct {
	AgentID      string
	WorkspaceID  string
	Period       string
	Status       string
	RevenueVND   int64
	ModelCostVND int64
	InfraCostVND *int64
	ProfitVND    *int64
}

// PlanTerms are the plan facts a usage line needs.
type PlanTerms struct {
	PlanKey  string
	Currency string
}

// UsageLine is one charge of a closed period, written as a usage_charge row. Day is
// the first day of the period.
type UsageLine struct {
	WorkspaceID string
	Meter       string
	PlanKey     string
	Day         time.Time
	Amount      int64
}

// usageMeter names the usage line of an agent. The meter is unique per agent, so
// two agents of one workspace keep one line each, and it does not name the agent
// as managed: the customer sees the meter on the invoice.
func usageMeter(agentID string) string {
	return "agent:" + agentID
}

// ListPricing returns the pricing rows, newest first, each with its state.
func (s *Service) ListPricing(ctx context.Context) ([]Pricing, error) {
	var rows []Pricing
	err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
		var err error
		rows, err = tx.ListPricing(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list pricing: %w", err)
	}
	now := s.now()
	for i := range rows {
		rows[i].State = stateAt(rows[i].EffectiveFrom, now)
	}
	return rows, nil
}

// CreatePricing stores a new pricing row. Existing rows are never changed. A row
// may start now or later, never in the past, because a price that applies to
// work already done would change what a customer was shown. A row with the same
// effective_from exists already: pricing_exists.
func (s *Service) CreatePricing(ctx context.Context, in PricingInput) (Pricing, error) {
	if err := in.Validate(); err != nil {
		return Pricing{}, err
	}
	if in.EffectiveFrom.Before(s.now()) {
		return Pricing{}, invalid("effective_from must not be in the past")
	}
	p := Pricing{
		EffectiveFrom: in.EffectiveFrom.UTC(), FxVNDPerUSD: in.FxVNDPerUSD, K: in.K,
		FloorVND: in.FloorVND, MonthlyFeeVND: in.MonthlyFeeVND, NoticeDays: in.NoticeDays,
		State: stateAt(in.EffectiveFrom, s.now()),
	}
	var stored Pricing
	var inserted bool
	err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
		var err error
		stored, inserted, err = tx.InsertPricing(ctx, p)
		return err
	})
	if err != nil {
		return Pricing{}, fmt.Errorf("create pricing: %w", err)
	}
	if !inserted {
		return Pricing{}, refusal(409, CodePricingExists, "a pricing row has this effective date already")
	}
	stored.State = p.State
	return stored, nil
}

// SwitchToMetering turns a free managed agent into a metered one. Metering starts
// after the notice days of the pricing row in force now. The customer receives the
// notice once.
//
// The notice is claimed, sent and the switch is written in one transaction. A send
// that fails returns notice_not_sent and rolls all three back, so the claim is
// released and a retry sends again. A committed switch means the notice was sent.
//
// The send runs inside the transaction, so the agent's row lock is held for the
// SMTP calls. A failure of the commit itself, after the send succeeded, rolls the
// claim back and a retry sends the notice again. A duplicate notice is the cost;
// a switch without one cannot happen.
func (s *Service) SwitchToMetering(ctx context.Context, by Actor, agentID string) (Agent, error) {
	now := s.now()
	err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
		row, err := tx.Lock(ctx, agentID)
		if errors.Is(err, ErrNotFound) {
			return notFound()
		}
		if err != nil {
			return err
		}
		if row.BillingMode == BillingMetered {
			return refusal(409, CodeAlreadyMetered, "the managed agent is already metered")
		}
		pricing, found, err := tx.PricingAt(ctx, now)
		if err != nil {
			return err
		}
		noticeDays, err := meteringNoticeDays(pricing, found)
		if err != nil {
			return err
		}
		meteredFrom := now.AddDate(0, 0, int(noticeDays))
		claimed, err := tx.ClaimMeteringNotice(ctx, agentID)
		if err != nil {
			return err
		}
		// Every database write comes before the send. A write that fails
		// rolls back with the claim, so no notice goes out for a switch that
		// did not happen. The send is the last step before the commit.
		if err := tx.SetMetering(ctx, agentID, meteredFrom); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, s.entry(by, row, audit.ActionManagedAgentMeteringScheduled, map[string]any{
			"metered_from": meteredFrom.UTC().Format(time.RFC3339),
		})); err != nil {
			return err
		}
		if claimed {
			return s.sendMeteringNotice(ctx, row, meteredFrom)
		}
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return Agent{}, notFound()
	}
	if errIsRefusal(err) {
		return Agent{}, err
	}
	if err != nil {
		return Agent{}, fmt.Errorf("switch managed agent to metering: %w", err)
	}
	return s.get(ctx, agentID)
}

// sendMeteringNotice emails the notice to each owner and admin of the workspace. A
// failure to send to any of them is notice_not_sent. A workspace with no address
// to send to is refused the same way, so metering is not switched without the
// customer hearing of it.
func (s *Service) sendMeteringNotice(ctx context.Context, row Agent, meteredFrom time.Time) error {
	refuse := func(reason string) error {
		s.log.Warn("managed agent: metering notice not sent", "agent_id", row.AgentID, "reason", reason)
		return refusal(502, CodeNoticeNotSent, "the notice could not be sent, so metering was not switched on")
	}
	if s.mail == nil || s.contacts == nil {
		return refuse("no mail sender is configured")
	}
	c, err := s.contacts.Contact(ctx, row.WorkspaceID)
	if err != nil {
		return refuse("owners were not read")
	}
	if len(c.Emails) == 0 {
		return refuse("the workspace has no owner or admin address")
	}
	for _, to := range c.Emails {
		if err := s.mail.SendMeteringNotice(ctx, to, meteredFrom); err != nil {
			return refuse("a send failed")
		}
	}
	return nil
}

// Margin returns one row per managed agent for the period, in the order of
// ListAgents. An open agent is computed from its task charges and its fee. A closed
// agent returns its snapshot unchanged.
func (s *Service) Margin(ctx context.Context, p Period) ([]MarginRow, error) {
	var rows []MarginRow
	err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
		agents, err := tx.ListAgents(ctx)
		if err != nil {
			return err
		}
		rows = make([]MarginRow, 0, len(agents))
		for _, a := range agents {
			row, err := s.rowFor(ctx, tx, a, p)
			if err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return nil
	})
	if errIsRefusal(err) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("read profit report: %w", err)
	}
	return rows, nil
}

// SetInfra stores the infra cost of one agent in an open period, and returns the
// agent's row. A closed period is period_closed.
func (s *Service) SetInfra(ctx context.Context, p Period, agentID string, infra int64) (MarginRow, error) {
	if infra < 0 {
		return MarginRow{}, invalid("infra_cost_vnd must not be negative")
	}
	var row MarginRow
	err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
		a, err := tx.Lock(ctx, agentID)
		if errors.Is(err, ErrNotFound) {
			return notFound()
		}
		if err != nil {
			return err
		}
		ok, err := tx.UpsertOpenInfra(ctx, a.AgentID, a.WorkspaceID, p.Key, infra)
		if err != nil {
			return err
		}
		if !ok {
			return refusal(409, CodePeriodClosed, "the period is closed")
		}
		row, err = s.rowFor(ctx, tx, a, p)
		return err
	})
	if errIsRefusal(err) {
		return MarginRow{}, err
	}
	if err != nil {
		return MarginRow{}, fmt.Errorf("set infra cost: %w", err)
	}
	return row, nil
}

// ClosePeriod snapshots the period for each managed agent that has charges or was
// metered in it, and returns how many snapshots this call wrote. Each agent is one
// transaction. A period that is closed already writes nothing, so a second close
// returns 0.
func (s *Service) ClosePeriod(ctx context.Context, by Actor, p Period) (int, error) {
	// A period still in progress can receive charges after its snapshot is
	// written, and those charges would then be in no invoice and no report.
	if s.now().Before(p.End) {
		return 0, refusal(409, CodePeriodNotEnded, "the period has not ended, so it cannot be closed")
	}
	var agents []Agent
	if err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
		var err error
		agents, err = tx.ListAgents(ctx)
		return err
	}); err != nil {
		return 0, fmt.Errorf("list managed agents for close: %w", err)
	}
	closed := 0
	for _, a := range agents {
		var wrote bool
		err := s.billing.InBillingTx(ctx, func(tx BillingTx) error {
			var err error
			wrote, err = s.closeAgent(ctx, tx, by, a, p)
			return err
		})
		if errIsRefusal(err) {
			return closed, err
		}
		if err != nil {
			return closed, fmt.Errorf("close period for managed agent: %w", err)
		}
		if wrote {
			closed++
		}
	}
	return closed, nil
}

// closeAgent writes the snapshot of one agent for the period, and its usage line,
// in the transaction. It reports false when nothing was to close.
func (s *Service) closeAgent(ctx context.Context, tx BillingTx, by Actor, a Agent, p Period) (bool, error) {
	snap, found, err := tx.LockSnapshot(ctx, a.AgentID, p.Key)
	if err != nil {
		return false, err
	}
	if found && snap.Status == StatusClosed {
		return false, nil
	}
	totals, err := tx.ChargeTotals(ctx, a.AgentID, p.Key)
	if err != nil {
		return false, err
	}
	if totals.Charges == 0 && !MonthlyFeeApplies(a.MeteredFrom, p.End) {
		return false, nil
	}
	fee, err := s.feeFor(ctx, tx, a, p)
	if err != nil {
		return false, err
	}
	revenue := totals.RevenueVND + fee
	var infra *int64
	if found {
		infra = snap.InfraCostVND
	}

	var plan PlanTerms
	if revenue > 0 {
		terms, ok, err := tx.PlanTerms(ctx, a.WorkspaceID)
		if err != nil {
			return false, err
		}
		// The usage invoice takes its currency from the plan, and a usage line has
		// no currency of its own. A plan in another currency would invoice these
		// amounts in the wrong unit, so the close is refused instead.
		if !ok || terms.Currency != money.Default {
			return false, refusal(409, CodeUsageLineBlocked,
				"the workspace has no subscription in the default currency, so the revenue has no usage invoice")
		}
		plan = terms
	}

	wrote, err := tx.CloseSnapshot(ctx, Snapshot{
		AgentID: a.AgentID, WorkspaceID: a.WorkspaceID, Period: p.Key, Status: StatusClosed,
		RevenueVND: revenue, ModelCostVND: totals.ModelCostVND, InfraCostVND: infra,
		ProfitVND: Profit(revenue, totals.ModelCostVND, infra),
	})
	if err != nil || !wrote {
		return false, err
	}
	if revenue > 0 {
		if err := tx.InsertUsageLine(ctx, UsageLine{
			WorkspaceID: a.WorkspaceID, Meter: usageMeter(a.AgentID), PlanKey: plan.PlanKey,
			Day: p.Start, Amount: revenue,
		}); err != nil {
			return false, err
		}
	}
	if err := audit.Record(ctx, tx, s.entry(by, a, audit.ActionManagedAgentPeriodClosed, map[string]any{
		"period": p.Key,
	})); err != nil {
		return false, err
	}
	return true, nil
}

// rowFor returns the report row of one agent for the period.
func (s *Service) rowFor(ctx context.Context, tx BillingTx, a Agent, p Period) (MarginRow, error) {
	snap, found, err := tx.Snapshot(ctx, a.AgentID, p.Key)
	if err != nil {
		return MarginRow{}, err
	}
	if found && snap.Status == StatusClosed {
		return MarginRow{
			AgentID: a.AgentID, WorkspaceID: a.WorkspaceID, WorkspaceName: a.WorkspaceName, Status: StatusClosed,
			RevenueVND: snap.RevenueVND, ModelCostVND: snap.ModelCostVND, InfraCostVND: snap.InfraCostVND,
			ProfitVND: snap.ProfitVND, Margin: MarginOf(snap.RevenueVND, snap.ProfitVND),
		}, nil
	}
	totals, err := tx.ChargeTotals(ctx, a.AgentID, p.Key)
	if err != nil {
		return MarginRow{}, err
	}
	fee, err := s.feeFor(ctx, tx, a, p)
	if err != nil {
		return MarginRow{}, err
	}
	var infra *int64
	if found {
		infra = snap.InfraCostVND
	}
	revenue := totals.RevenueVND + fee
	profit := Profit(revenue, totals.ModelCostVND, infra)
	return MarginRow{
		AgentID: a.AgentID, WorkspaceID: a.WorkspaceID, WorkspaceName: a.WorkspaceName, Status: StatusOpen,
		RevenueVND: revenue, ModelCostVND: totals.ModelCostVND, InfraCostVND: infra,
		ProfitVND: profit, Margin: MarginOf(revenue, profit),
	}, nil
}

// feeFor returns the monthly fee an agent owes for the period: the fee of the
// pricing row in force at the start of the period, when the agent was metered in
// it. A row without that fee refuses with pricing_not_configured.
func (s *Service) feeFor(ctx context.Context, tx BillingTx, a Agent, p Period) (int64, error) {
	if !MonthlyFeeApplies(a.MeteredFrom, p.End) {
		return 0, nil
	}
	pricing, found, err := tx.PricingAt(ctx, p.Start)
	if err != nil {
		return 0, err
	}
	if !found || pricing.MonthlyFeeVND == nil {
		return 0, refusal(409, CodePricingNotConfigured,
			"the pricing in force at the start of the period has no monthly fee")
	}
	return *pricing.MonthlyFeeVND, nil
}
