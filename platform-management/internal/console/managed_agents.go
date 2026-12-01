package console

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/TuPK/multica/platform-management/internal/managedagent"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Managed agents. The Delegora server
// creates a managed agent and renames it; the platform changes its free task cap,
// pauses it and resumes it. Support lists them; only system_admin writes. The
// route table admits both roles, and a write by support is answered 403 here.

// ManagedAgentOps is the managed agent service. *managedagent.Service is one.
type ManagedAgentOps interface {
	List(ctx context.Context, workspaceID string) ([]managedagent.Agent, error)
	Create(ctx context.Context, by managedagent.Actor, in managedagent.CreateInput) (managedagent.Agent, error)
	Update(ctx context.Context, by managedagent.Actor, agentID string, in managedagent.UpdateInput) (managedagent.Agent, error)
	Pause(ctx context.Context, by managedagent.Actor, agentID string) (managedagent.Agent, error)
	Resume(ctx context.Context, by managedagent.Actor, agentID string) (managedagent.Agent, error)
	// The billing methods are Phase 2: pricing rows, the switch to metering, the
	// profit report, the infra cost of an open period and the close of a period.
	ListPricing(ctx context.Context) ([]managedagent.Pricing, error)
	CreatePricing(ctx context.Context, in managedagent.PricingInput) (managedagent.Pricing, error)
	SwitchToMetering(ctx context.Context, by managedagent.Actor, agentID string) (managedagent.Agent, error)
	Margin(ctx context.Context, p managedagent.Period) ([]managedagent.MarginRow, error)
	SetInfra(ctx context.Context, p managedagent.Period, agentID string, infra int64) (managedagent.MarginRow, error)
	ClosePeriod(ctx context.Context, by managedagent.Actor, p managedagent.Period) (int, error)
}

// managedAgentJSON is the ManagedAgent object of the contract. It has no model,
// custom args, env or MCP config.
func managedAgentJSON(a managedagent.Agent) map[string]any {
	var meteredFrom any
	if a.MeteredFrom != nil {
		meteredFrom = ts(*a.MeteredFrom)
	}
	return map[string]any{
		"agent_id": a.AgentID, "workspace_id": a.WorkspaceID, "workspace_name": a.WorkspaceName,
		"runtime_id": a.RuntimeID, "billing_mode": a.BillingMode, "status": a.Status,
		"free_task_cap": a.FreeTaskCap, "metered_from": meteredFrom, "created_at": ts(a.CreatedAt),
	}
}

// managedAgentCaller answers whether the signed-in staff member may use a managed
// agent route. A role without read access gets the flat 404. A write by a role
// without write access gets 403 forbidden. It returns the actor.
func (h *Handler) managedAgentCaller(w http.ResponseWriter, r *http.Request, write bool) (actor, bool) {
	if _, ok := h.scopeFor(w, r, staff.ActionManagedAgentsRead); !ok {
		return actor{}, false
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return actor{}, false
	}
	if write && staff.Allowed(a.Role, staff.ActionManagedAgentsWrite) == staff.None {
		writeError(w, forbidden())
		return actor{}, false
	}
	return a, true
}

// failManaged answers a refusal of the managed agent service with its status and
// code. Any other error is a 500.
func (h *Handler) failManaged(w http.ResponseWriter, r *http.Request, op string, err error) {
	var me *managedagent.Error
	if errors.As(err, &me) {
		writeError(w, &apiError{Status: me.Status, Code: me.Code, Message: me.Message})
		return
	}
	h.fail(w, r, op, err)
}

// decodeManagedBody reads a request body. Any malformed body, unknown fields
// included, is invalid_request for these routes.
func decodeManagedBody(w http.ResponseWriter, r *http.Request, v any) *apiError {
	if perr := decodeBody(w, r, v); perr != nil {
		return badRequest("invalid_request", perr.Message)
	}
	return nil
}

type managedCreateBody struct {
	WorkspaceID string  `json:"workspace_id"`
	RuntimeID   string  `json:"runtime_id"`
	Name        string  `json:"name"`
	Model       string  `json:"model"`
	FreeTaskCap *int64  `json:"free_task_cap"`
	Description *string `json:"description"`
}

type managedUpdateBody struct {
	FreeTaskCap *int64  `json:"free_task_cap"`
	Name        *string `json:"name"`
	Model       *string `json:"model"`
}

// listManagedAgents returns the managed agents, optionally of one workspace.
func (h *Handler) listManagedAgents(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.managedAgentCaller(w, r, false); !ok {
		return
	}
	workspaceID := ""
	if raw := r.URL.Query().Get("workspace_id"); raw != "" {
		id, perr := cleanManagedID("workspace_id", raw)
		if perr != nil {
			writeError(w, perr)
			return
		}
		workspaceID = id
	}
	rows, err := h.ManagedAgents.List(r.Context(), workspaceID)
	if err != nil {
		h.failManaged(w, r, "list managed rows", err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, a := range rows {
		out = append(out, managedAgentJSON(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"managed_agents": out})
}

// createManagedAgent has the Delegora server create the agent. The server writes
// the managed row with the cap.
func (h *Handler) createManagedAgent(w http.ResponseWriter, r *http.Request) {
	a, ok := h.managedAgentCaller(w, r, true)
	if !ok {
		return
	}
	var body managedCreateBody
	if perr := decodeManagedBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	in, perr := parseManagedCreate(body)
	if perr != nil {
		writeError(w, perr)
		return
	}
	row, err := h.ManagedAgents.Create(r.Context(), a.managedActor(), in)
	if err != nil {
		h.failManaged(w, r, "create managed row", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"managed_agent": managedAgentJSON(row)})
}

// updateManagedAgent changes the free task cap, and the name or the model.
func (h *Handler) updateManagedAgent(w http.ResponseWriter, r *http.Request) {
	a, ok := h.managedAgentCaller(w, r, true)
	if !ok {
		return
	}
	id, perr := pathID(r, "agent_id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	var body managedUpdateBody
	if perr := decodeManagedBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	in, perr := parseManagedUpdate(body)
	if perr != nil {
		writeError(w, perr)
		return
	}
	row, err := h.ManagedAgents.Update(r.Context(), a.managedActor(), id, in)
	if err != nil {
		h.failManaged(w, r, "update managed row", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"managed_agent": managedAgentJSON(row)})
}

// pauseManagedAgent sets a managed agent to paused.
func (h *Handler) pauseManagedAgent(w http.ResponseWriter, r *http.Request) {
	h.setManagedStatus(w, r, true)
}

// resumeManagedAgent sets a managed agent to active.
func (h *Handler) resumeManagedAgent(w http.ResponseWriter, r *http.Request) {
	h.setManagedStatus(w, r, false)
}

func (h *Handler) setManagedStatus(w http.ResponseWriter, r *http.Request, pause bool) {
	a, ok := h.managedAgentCaller(w, r, true)
	if !ok {
		return
	}
	id, perr := pathID(r, "agent_id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	var row managedagent.Agent
	var err error
	if pause {
		row, err = h.ManagedAgents.Pause(r.Context(), a.managedActor(), id)
	} else {
		row, err = h.ManagedAgents.Resume(r.Context(), a.managedActor(), id)
	}
	if err != nil {
		h.failManaged(w, r, "change managed row status", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"managed_agent": managedAgentJSON(row)})
}

// managedActor is the actor of a managed agent write.
func (a actor) managedActor() managedagent.Actor {
	return managedagent.Actor{ID: a.ID, Label: a.Email}
}

// parseManagedCreate checks a create body. Every field but description is
// required, and free_task_cap is a whole number from 0 to the column's maximum.
func parseManagedCreate(b managedCreateBody) (managedagent.CreateInput, *apiError) {
	var in managedagent.CreateInput
	ws, perr := cleanManagedID("workspace_id", b.WorkspaceID)
	if perr != nil {
		return in, perr
	}
	rt, perr := cleanManagedID("runtime_id", b.RuntimeID)
	if perr != nil {
		return in, perr
	}
	name, perr := cleanManagedText("name", b.Name)
	if perr != nil {
		return in, perr
	}
	model, perr := cleanManagedText("model", b.Model)
	if perr != nil {
		return in, perr
	}
	if b.FreeTaskCap == nil {
		return in, badRequest("invalid_request", "free_task_cap is required")
	}
	capacity, perr := cleanManagedCap(*b.FreeTaskCap)
	if perr != nil {
		return in, perr
	}
	description := ""
	if b.Description != nil {
		description = strings.TrimSpace(*b.Description)
		if hasNUL(description) {
			return in, badRequest("invalid_request", "description contains a NUL character")
		}
	}
	return managedagent.CreateInput{
		WorkspaceID: ws, RuntimeID: rt, Name: name, Model: model, FreeTaskCap: capacity, Description: description,
	}, nil
}

// parseManagedUpdate checks a change. At least one of free_task_cap, name and model
// must be sent; a field that is sent is checked the same way as on create.
func parseManagedUpdate(b managedUpdateBody) (managedagent.UpdateInput, *apiError) {
	var in managedagent.UpdateInput
	if b.FreeTaskCap == nil && b.Name == nil && b.Model == nil {
		return in, badRequest("invalid_request", "send at least one of free_task_cap, name or model")
	}
	if b.FreeTaskCap != nil {
		capacity, perr := cleanManagedCap(*b.FreeTaskCap)
		if perr != nil {
			return in, perr
		}
		in.FreeTaskCap = &capacity
	}
	if b.Name != nil {
		name, perr := cleanManagedText("name", *b.Name)
		if perr != nil {
			return in, perr
		}
		in.Name = &name
	}
	if b.Model != nil {
		model, perr := cleanManagedText("model", *b.Model)
		if perr != nil {
			return in, perr
		}
		in.Model = &model
	}
	return in, nil
}

// cleanManagedID returns the canonical form of a UUID field.
func cleanManagedID(field, s string) (string, *apiError) {
	id, ok := canonicalUUID(strings.TrimSpace(s))
	if !ok {
		return "", badRequest("invalid_request", field+" must be a UUID")
	}
	return id, nil
}

// cleanManagedText trims a name or a model, which must not be blank.
func cleanManagedText(field, s string) (string, *apiError) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", badRequest("invalid_request", field+" must not be empty")
	}
	if hasNUL(s) {
		return "", badRequest("invalid_request", field+" contains a NUL character")
	}
	return s, nil
}

// cleanManagedCap checks a free task cap: a whole number from 0 to the largest
// value the database column holds.
func cleanManagedCap(v int64) (int32, *apiError) {
	if v < 0 || v > math.MaxInt32 {
		return 0, badRequest("invalid_request", "free_task_cap must be a whole number from 0 to 2147483647")
	}
	return int32(v), nil
}
