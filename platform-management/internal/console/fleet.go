package console

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/TuPK/multica/platform-management/internal/fleet"
	"github.com/TuPK/multica/platform-management/internal/fleetadmin"
	"github.com/TuPK/multica/platform-management/internal/modelgateway"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// The managed machines and the model caps. System_admin reads and writes them. The
// write routes admit every staff role, so that a role that cannot write is told 403
// forbidden and not the 404 of a route that does not exist.

// FleetOps is what the console does to the managed machines and the model caps.
// *fleetadmin.Admin is one.
type FleetOps interface {
	ListNodes(ctx context.Context) ([]fleetadmin.NodeView, error)
	StopNode(ctx context.Context, by fleetadmin.Actor, nodeID string) (fleet.Node, error)
	RemoveNode(ctx context.Context, by fleetadmin.Actor, nodeID string) (fleet.Node, error)
	ListCaps(ctx context.Context) ([]modelgateway.CapRow, error)
	SetCap(ctx context.Context, by fleetadmin.Actor, in fleetadmin.SetCapInput) error
}

// fleetOps returns the fleet service, or answers 503 when the platform has none.
func (h *Handler) fleetOps(w http.ResponseWriter) (FleetOps, bool) {
	if h.Fleet == nil {
		writeError(w, &apiError{Status: http.StatusServiceUnavailable, Code: "fleet_unavailable", Message: "managed machines are not configured"})
		return nil, false
	}
	return h.Fleet, true
}

// fleetWriter answers whether the signed-in staff member may change the fleet, and
// returns them as the actor. A role without fleet.write gets 403 forbidden.
func (h *Handler) fleetWriter(w http.ResponseWriter, r *http.Request) (fleetadmin.Actor, bool) {
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return fleetadmin.Actor{}, false
	}
	if staff.Allowed(a.Role, staff.ActionFleetWrite) == staff.None {
		writeError(w, forbidden())
		return fleetadmin.Actor{}, false
	}
	return fleetadmin.Actor{ID: a.ID, Label: a.Email}, true
}

// fleetNodeJSON is a machine as the console shows it. It has no token, hash, owner or
// machine name: nothing a person could sign in with or reach the machine by.
func fleetNodeJSON(n fleet.Node) map[string]any {
	return map[string]any{
		"id": n.ID, "workspace_id": n.WorkspaceID, "name": n.Name, "status": n.Status,
		"last_active_at": ts(n.LastActiveAt), "created_at": ts(n.CreatedAt),
	}
}

func capRowJSON(kind, workspaceID string, capMicroUSD int64) map[string]any {
	var ws any
	if workspaceID != "" && workspaceID != modelgateway.NilWorkspaceID {
		ws = workspaceID
	}
	return map[string]any{"kind": kind, "workspace_id": ws, "cap_micro_usd": capMicroUSD}
}

// failFleet answers a refusal of the fleet service. The text of a machine host error
// is for the log; the client gets a fixed message.
func (h *Handler) failFleet(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, fleet.ErrNoSuchNode):
		writeError(w, notFound())
	case errors.Is(err, fleet.ErrNodeState):
		writeError(w, &apiError{Status: http.StatusConflict, Code: "node_state", Message: "the machine is not in a state that allows this"})
	case errors.Is(err, fleet.ErrHost):
		h.Log.Error("console: "+op+" failed at the machine host", "path", r.URL.Path, "error", err)
		writeError(w, &apiError{Status: http.StatusBadGateway, Code: "host_unavailable", Message: "the machine host did not complete the call"})
	case errors.Is(err, modelgateway.ErrInvalidCap):
		writeError(w, badRequest("invalid_request", strings.TrimPrefix(err.Error(), modelgateway.ErrInvalidCap.Error()+": ")))
	default:
		h.fail(w, r, op, err)
	}
}

// listFleetNodes lists the machines with their status, last activity and the model
// spend of their workspace this month.
func (h *Handler) listFleetNodes(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionFleetRead); !ok {
		return
	}
	ops, ok := h.fleetOps(w)
	if !ok {
		return
	}
	nodes, err := ops.ListNodes(r.Context())
	if err != nil {
		h.fail(w, r, "list machines", err)
		return
	}
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		j := fleetNodeJSON(n.Node)
		j["month_cost_micro_usd"] = n.MonthCostMicroUSD
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": out})
}

// stopFleetNode stops a machine and keeps its data.
func (h *Handler) stopFleetNode(w http.ResponseWriter, r *http.Request) {
	by, ok := h.fleetWriter(w, r)
	if !ok {
		return
	}
	ops, ok := h.fleetOps(w)
	if !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	n, err := ops.StopNode(r.Context(), by, id)
	if err != nil {
		h.failFleet(w, r, "stop machine", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": fleetNodeJSON(n)})
}

// removeFleetNode removes a machine, keeping its data, and deletes its record.
func (h *Handler) removeFleetNode(w http.ResponseWriter, r *http.Request) {
	by, ok := h.fleetWriter(w, r)
	if !ok {
		return
	}
	ops, ok := h.fleetOps(w)
	if !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	n, err := ops.RemoveNode(r.Context(), by, id)
	if err != nil {
		h.failFleet(w, r, "remove machine", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true, "node_id": n.ID})
}

// listModelCaps lists the cap settings, in micro-USD (1 000 000 is one US dollar).
func (h *Handler) listModelCaps(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionFleetRead); !ok {
		return
	}
	ops, ok := h.fleetOps(w)
	if !ok {
		return
	}
	rows, err := ops.ListCaps(r.Context())
	if err != nil {
		h.fail(w, r, "list model caps", err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, c := range rows {
		j := capRowJSON(c.Kind, c.WorkspaceID, c.CapMicroUSD)
		j["updated_at"] = ts(c.UpdatedAt)
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"caps": out})
}

type setCapBody struct {
	Kind        string `json:"kind"`
	WorkspaceID string `json:"workspace_id"`
	CapMicroUSD *int64 `json:"cap_micro_usd"`
}

// setModelCap sets one cap, in micro-USD. The kind is global_daily (all workspaces,
// per UTC day), workspace_monthly_default (per workspace, per UTC month) or
// workspace_monthly (one workspace, which needs workspace_id).
func (h *Handler) setModelCap(w http.ResponseWriter, r *http.Request) {
	by, ok := h.fleetWriter(w, r)
	if !ok {
		return
	}
	ops, ok := h.fleetOps(w)
	if !ok {
		return
	}
	var body setCapBody
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	if body.CapMicroUSD == nil {
		writeError(w, badRequest("invalid_request", "cap_micro_usd is required"))
		return
	}
	in := fleetadmin.SetCapInput{Kind: body.Kind, WorkspaceID: body.WorkspaceID, CapMicroUSD: *body.CapMicroUSD}
	if in.WorkspaceID != "" {
		id, ok := canonicalUUID(in.WorkspaceID)
		if !ok {
			writeError(w, badRequest("invalid_request", "workspace_id is not a UUID"))
			return
		}
		in.WorkspaceID = id
	}
	if err := modelgateway.ValidateSetCap(in); err != nil {
		h.failFleet(w, r, "validate model cap", err)
		return
	}
	if err := ops.SetCap(r.Context(), by, in); err != nil {
		h.failFleet(w, r, "set model cap", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cap": capRowJSON(in.Kind, in.WorkspaceID, in.CapMicroUSD)})
}
