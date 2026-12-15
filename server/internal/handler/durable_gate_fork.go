package handler

import (
	"errors"
	"net/http"

	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// GateRequest is a reviewer's or QA run's gate result (durable plan Phase 2).
type GateRequest struct {
	Result      string   `json:"result"`
	ReasonCodes []string `json:"reason_codes"`
	Note        string   `json:"note"`
}

// GateResponse is the stored gate result.
type GateResponse struct {
	ID          string   `json:"id"`
	TaskID      string   `json:"task_id"`
	Result      string   `json:"result"`
	ReasonCodes []string `json:"reason_codes"`
}

// RecordStepGate stores the gate result of the calling agent's own run. Only an agent records a
// gate, and the run is named by the X-Task-ID the platform sends with the agent's request.
func (h *Handler) RecordStepGate(w http.ResponseWriter, r *http.Request) {
	workspaceID := h.resolveWorkspaceID(r)
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	actorType, actorID := h.resolveActor(r, userID, workspaceID)
	if actorType != "agent" {
		writeErrorCode(w, http.StatusForbidden, "not_gate_run", "only an agent records a gate, through its own run")
		return
	}
	agentID, ok := parseUUIDOrBadRequest(w, actorID, "actor id")
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace_id")
	if !ok {
		return
	}
	taskID, err := util.ParseUUID(r.Header.Get("X-Task-ID"))
	if err != nil {
		writeErrorCode(w, http.StatusForbidden, "not_gate_run", "the request is not from a run: X-Task-ID is missing or not a run id")
		return
	}
	var req GateRequest
	if !decodeInitiativeBody(w, r, &req) {
		return
	}
	svc := &service.StepService{Queries: h.Queries}
	gate, err := svc.RecordGate(r.Context(), wsUUID, agentID, taskID, service.GateInput{
		Result: req.Result, ReasonCodes: req.ReasonCodes, Note: req.Note,
	})
	switch {
	case errors.Is(err, service.ErrGateInvalid):
		writeErrorCode(w, http.StatusBadRequest, "gate_invalid", err.Error())
		return
	case errors.Is(err, service.ErrNotGateRun):
		writeErrorCode(w, http.StatusForbidden, "not_gate_run", err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not record the gate")
		return
	}
	writeJSON(w, http.StatusOK, gateResponse(gate))
}

func gateResponse(g db.WorkGate) GateResponse {
	codes := g.ReasonCodes
	if codes == nil {
		codes = []string{}
	}
	return GateResponse{
		ID: util.UUIDToString(g.ID), TaskID: util.UUIDToString(g.TaskID), Result: g.Result, ReasonCodes: codes,
	}
}
