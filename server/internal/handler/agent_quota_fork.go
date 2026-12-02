package handler

import (
	"log/slog"
	"net/http"

	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/logger"
	"github.com/TuPK/multica/server/internal/planlimit"
)

// AgentQuotaResponse is the body of GET /api/agent-quota. Limit is null when the
// agents gate is not enforced for the workspace.
type AgentQuotaResponse struct {
	Limit *int64 `json:"limit"`
	Used  int64  `json:"used"`
}

// GetAgentQuota reports the plan's agent limit and the agents that take a slot,
// so a client can check room before it installs a team. It only reads: creation
// still refuses with 402 at the limit (CreateAgent).
func (h *Handler) GetAgentQuota(w http.ResponseWriter, r *http.Request) {
	wsUUID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	used, err := planlimit.CountAgents(h.Queries, wsUUID)(r.Context())
	if err != nil {
		slog.Warn("agent quota count failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to read agent quota")
		return
	}
	resp := AgentQuotaResponse{Used: used}
	if gate := h.resolvePlanGate(r.Context(), wsUUID, entitlement.GateAgents); gate.Enforced {
		limit := gate.Limit
		resp.Limit = &limit
	}
	writeJSON(w, http.StatusOK, resp)
}
