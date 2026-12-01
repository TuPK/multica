package managedagent

import (
	"encoding/json"
	"time"
)

// The response objects of the Phase 2 routes (platform API contract, Phase 2). The
// key names live here, and the console passes these maps through, so the console
// package names no content table in its code.

// PricingJSON is the ManagedAgentPricing object. A decimal is written as a JSON
// number with its exact digits, and a value that is not set is null.
func PricingJSON(p Pricing) map[string]any {
	return map[string]any{
		"id":              p.ID,
		"effective_from":  p.EffectiveFrom.UTC().Format(time.RFC3339Nano),
		"fx_vnd_per_usd":  decimalJSON(p.FxVNDPerUSD),
		"k":               decimalJSON(p.K),
		"floor_vnd":       intJSON(p.FloorVND),
		"monthly_fee_vnd": intJSON(p.MonthlyFeeVND),
		"notice_days":     intJSON(p.NoticeDays),
		"state":           p.State,
		"created_at":      p.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// PricingListJSON is the list of pricing rows, an empty array when there are none.
func PricingListJSON(rows []Pricing) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		out = append(out, PricingJSON(p))
	}
	return out
}

// MarginRowJSON is the MarginRow object of the profit report.
func MarginRowJSON(r MarginRow) map[string]any {
	var margin any
	if r.Margin != nil {
		margin = *r.Margin
	}
	return map[string]any{
		"agent_id":       r.AgentID,
		"workspace_id":   r.WorkspaceID,
		"workspace_name": r.WorkspaceName,
		"status":         r.Status,
		"revenue_vnd":    r.RevenueVND,
		"model_cost_vnd": r.ModelCostVND,
		"infra_cost_vnd": intJSON(r.InfraCostVND),
		"profit_vnd":     intJSON(r.ProfitVND),
		"margin":         margin,
	}
}

// MarginReportJSON is the body of the profit report of one period.
func MarginReportJSON(p Period, rows []MarginRow) map[string]any {
	agents := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		agents = append(agents, MarginRowJSON(r))
	}
	return map[string]any{"period": p.Key, "agents": agents}
}

func decimalJSON(s *string) any {
	if s == nil {
		return nil
	}
	return json.Number(*s)
}

func intJSON(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
