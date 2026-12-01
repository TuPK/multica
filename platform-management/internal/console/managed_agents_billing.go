package console

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/TuPK/multica/platform-management/internal/managedagent"
)

// Managed agent billing routes (platform API Phase 2): the pricing rows, the switch
// to metering, the profit report, the infra cost typed in for an open period and
// the close of a period. Support reads the pricing and the report. Only system_admin
// writes, and a write by support is answered 403 by the handler, as in Phase 1.
// The rules and the response objects are in internal/managedagent.

// managedPricingBody is the body of POST .../managed-agents/pricing. The decimal
// values are kept raw, so the service sees the exact text, and a quoted value is
// refused there.
type managedPricingBody struct {
	EffectiveFrom *string          `json:"effective_from"`
	FxVNDPerUSD   *json.RawMessage `json:"fx_vnd_per_usd"`
	K             *json.RawMessage `json:"k"`
	FloorVND      *int64           `json:"floor_vnd"`
	MonthlyFeeVND *int64           `json:"monthly_fee_vnd"`
	NoticeDays    *int64           `json:"notice_days"`
}

// managedInfraBody is the body of PUT .../margin/{period}/{agent_id}/infra.
type managedInfraBody struct {
	InfraCostVND *int64 `json:"infra_cost_vnd"`
}

// listManagedPricing returns the pricing rows, newest first.
func (h *Handler) listManagedPricing(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.managedAgentCaller(w, r, false); !ok {
		return
	}
	rows, err := h.ManagedAgents.ListPricing(r.Context())
	if err != nil {
		h.failManaged(w, r, "list pricing rows", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pricing": managedagent.PricingListJSON(rows)})
}

// createManagedPricing stores a new pricing row. Existing rows are never changed.
func (h *Handler) createManagedPricing(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.managedAgentCaller(w, r, true); !ok {
		return
	}
	var body managedPricingBody
	if perr := decodeManagedBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	in, perr := parsePricingBody(body)
	if perr != nil {
		writeError(w, perr)
		return
	}
	row, err := h.ManagedAgents.CreatePricing(r.Context(), in)
	if err != nil {
		h.failManaged(w, r, "create pricing row", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"pricing": managedagent.PricingJSON(row)})
}

// switchManagedMetering schedules the switch to metering of one managed agent and
// sends the customer the notice.
func (h *Handler) switchManagedMetering(w http.ResponseWriter, r *http.Request) {
	a, ok := h.managedAgentCaller(w, r, true)
	if !ok {
		return
	}
	id, perr := pathID(r, "agent_id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	row, err := h.ManagedAgents.SwitchToMetering(r.Context(), a.managedActor(), id)
	if err != nil {
		h.failManaged(w, r, "switch managed row to metering", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"managed_agent": managedAgentJSON(row)})
}

// getManagedMargin returns the profit report of one UTC month: one row per managed
// agent, in the period given as the period query value.
func (h *Handler) getManagedMargin(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.managedAgentCaller(w, r, false); !ok {
		return
	}
	p, err := managedagent.ParsePeriod(r.URL.Query().Get("period"))
	if err != nil {
		h.failManaged(w, r, "read period", err)
		return
	}
	rows, err := h.ManagedAgents.Margin(r.Context(), p)
	if err != nil {
		h.failManaged(w, r, "read profit report", err)
		return
	}
	writeJSON(w, http.StatusOK, managedagent.MarginReportJSON(p, rows))
}

// closeManagedPeriod snapshots one month for each managed agent with charges in it.
func (h *Handler) closeManagedPeriod(w http.ResponseWriter, r *http.Request) {
	a, ok := h.managedAgentCaller(w, r, true)
	if !ok {
		return
	}
	p, err := managedagent.ParsePeriod(r.PathValue("period"))
	if err != nil {
		h.failManaged(w, r, "read period", err)
		return
	}
	n, err := h.ManagedAgents.ClosePeriod(r.Context(), a.managedActor(), p)
	if err != nil {
		h.failManaged(w, r, "close period", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"closed": n})
}

// setManagedInfra stores the infra cost of one agent in an open period, and returns
// the agent's row of the report.
func (h *Handler) setManagedInfra(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.managedAgentCaller(w, r, true); !ok {
		return
	}
	p, err := managedagent.ParsePeriod(r.PathValue("period"))
	if err != nil {
		h.failManaged(w, r, "read period", err)
		return
	}
	id, perr := pathID(r, "agent_id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	var body managedInfraBody
	if perr := decodeManagedBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	if body.InfraCostVND == nil {
		writeError(w, badRequest("invalid_request", "infra_cost_vnd is required"))
		return
	}
	if *body.InfraCostVND < 0 {
		writeError(w, badRequest("invalid_request", "infra_cost_vnd must be a whole number from 0 up"))
		return
	}
	row, err := h.ManagedAgents.SetInfra(r.Context(), p, id, *body.InfraCostVND)
	if err != nil {
		h.failManaged(w, r, "set infra cost", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"margin": managedagent.MarginRowJSON(row)})
}

// parsePricingBody checks a pricing body: effective_from is required and must be an
// RFC 3339 time, and the values must pass the same checks the service applies.
func parsePricingBody(b managedPricingBody) (managedagent.PricingInput, *apiError) {
	var in managedagent.PricingInput
	if b.EffectiveFrom == nil {
		return in, badRequest("invalid_request", "effective_from is required")
	}
	at, err := time.Parse(time.RFC3339Nano, *b.EffectiveFrom)
	if err != nil {
		return in, badRequest("invalid_request", "effective_from must be an RFC 3339 time")
	}
	in.EffectiveFrom = at
	if b.FxVNDPerUSD != nil {
		s := string(*b.FxVNDPerUSD)
		in.FxVNDPerUSD = &s
	}
	if b.K != nil {
		s := string(*b.K)
		in.K = &s
	}
	in.FloorVND = b.FloorVND
	in.MonthlyFeeVND = b.MonthlyFeeVND
	in.NoticeDays = b.NoticeDays
	if err := in.Validate(); err != nil {
		var me *managedagent.Error
		if errors.As(err, &me) {
			return in, badRequest("invalid_request", me.Message)
		}
		return in, badRequest("invalid_request", "the pricing row is not valid")
	}
	return in, nil
}
