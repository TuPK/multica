package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/managedagent"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Managed agents. The operator creates an
// agent in a customer workspace through CreateManagedAgent, which reuses
// CreateAgent. Every other write to a managed agent goes through the existing
// agent routes, and canManageAgent refuses them for anyone but the operator.
// Everything here sits behind the managed_agents flag: with the flag off no
// managed row is read or written, and every response is what it was before.

// maxManagedCreateBodyBytes bounds the operator create body. CreateAgent's own
// limit applies to the decoded request.
const maxManagedCreateBodyBytes = 1 << 20

// managedCreate carries the operator's create request into CreateAgent through
// the request context. Only CreateManagedAgent sets it, after the operator and
// flag checks, so a client cannot reach the managed row insert on its own.
type managedCreate struct {
	FreeTaskCap int32
}

type managedCreateKey struct{}

// managedAgentsOn reports whether the managed_agents flag is on.
func (h *Handler) managedAgentsOn(ctx context.Context) bool {
	return featureflags.ManagedAgentsEnabled(ctx, h.FeatureFlags)
}

// isManagedOperator reports whether the request acts as the managed-agent
// operator. An agent acting through a task token is never the operator.
func (h *Handler) isManagedOperator(r *http.Request) bool {
	userID := requestUserID(r)
	actorType, _ := h.resolveActor(r, userID, h.resolveWorkspaceID(r))
	if actsAsAgent(r, actorType) {
		return false
	}
	return managedagent.IsOperator(userID, h.cfg.ManagedAgentOperatorUserID)
}

// managedRowFor returns the managed row of agentID, and false when the agent is
// not managed.
func (h *Handler) managedRowFor(ctx context.Context, agentID pgtype.UUID) (db.ManagedAgent, bool, error) {
	row, err := h.Queries.GetManagedAgentByAgentID(ctx, agentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ManagedAgent{}, false, nil
	}
	if err != nil {
		return db.ManagedAgent{}, false, err
	}
	return row, true, nil
}

// agentIsManaged reports whether agentID is managed. agentToResponse calls it
// and has no request, so the lookup uses a background context. A lookup error
// reports true: an agent that cannot be identified keeps its fields hidden.
func (h *Handler) agentIsManaged(agentID pgtype.UUID) bool {
	ctx := context.Background()
	if !h.managedAgentsOn(ctx) {
		return false
	}
	_, ok, err := h.managedRowFor(ctx, agentID)
	if err != nil {
		slog.Warn("managed agent lookup failed; hiding agent fields", "agent_id", uuidToString(agentID), "error", err)
		return true
	}
	return ok
}

// hideManagedAgentFields blanks the fields a non-operator may not read on a
// managed agent. The JSON keys stay, so the response shape is unchanged.
func hideManagedAgentFields(resp *AgentResponse) {
	view := managedagent.HideAgent(managedagent.AgentView{
		Model:             resp.Model,
		CustomArgs:        resp.CustomArgs,
		HasCustomEnv:      resp.HasCustomEnv,
		CustomEnvKeyCount: resp.CustomEnvKeyCount,
		McpConfig:         resp.McpConfig,
	})
	resp.Model = view.Model
	resp.CustomArgs = view.CustomArgs
	resp.HasCustomEnv = view.HasCustomEnv
	resp.CustomEnvKeyCount = view.CustomEnvKeyCount
	resp.McpConfig = view.McpConfig
	resp.McpConfigRedacted = true
}

// redactManagedAgentForViewer hides the managed fields of resp unless the request
// is the operator's. A response that is not managed is left alone.
func (h *Handler) redactManagedAgentForViewer(r *http.Request, resp *AgentResponse) {
	if !resp.Managed || h.isManagedOperator(r) {
		return
	}
	hideManagedAgentFields(resp)
}

// managedWriteAllowed reports whether the request may change agent. A managed
// agent changes only through the operator. A lookup error refuses the write.
func (h *Handler) managedWriteAllowed(r *http.Request, agent db.Agent) bool {
	if !h.managedAgentsOn(r.Context()) {
		return true
	}
	_, ok, err := h.managedRowFor(r.Context(), agent.ID)
	if err != nil {
		slog.Warn("managed agent lookup failed; refusing write", "agent_id", uuidToString(agent.ID), "error", err)
		return false
	}
	if !ok {
		return true
	}
	return h.isManagedOperator(r)
}

// CreateManagedAgent creates an agent in a customer workspace and marks it as
// managed in the same transaction. The operator sends the CreateAgent body plus
// free_task_cap. The route answers 404 while the flag is off and 403 for anyone
// who is not the operator.
func (h *Handler) CreateManagedAgent(w http.ResponseWriter, r *http.Request) {
	if !h.managedAgentsOn(r.Context()) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !h.isManagedOperator(r) {
		writeError(w, http.StatusForbidden, "only the managed agent operator can create managed agents")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxManagedCreateBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var in struct {
		RuntimeID   string `json:"runtime_id"`
		FreeTaskCap *int32 `json:"free_task_cap"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.FreeTaskCap == nil || *in.FreeTaskCap < 0 {
		writeError(w, http.StatusBadRequest, "free_task_cap is required and must be 0 or more")
		return
	}
	runtimeID, ok := parseUUIDOrBadRequest(w, in.RuntimeID, "runtime_id")
	if !ok {
		return
	}
	workspaceID, err := util.ParseUUID(h.resolveWorkspaceID(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid workspace")
		return
	}
	runtime, err := h.Queries.GetAgentRuntime(r.Context(), runtimeID)
	if err != nil || runtime.WorkspaceID != workspaceID {
		writeError(w, http.StatusBadRequest, "invalid runtime_id")
		return
	}
	// A managed agent runs on the operator's runtime, so the runtime must be
	// connected before the agent exists.
	if runtime.Status != "online" {
		writeError(w, http.StatusConflict, "runtime is offline")
		return
	}

	ctx := context.WithValue(r.Context(), managedCreateKey{}, managedCreate{FreeTaskCap: *in.FreeTaskCap})
	createReq := r.WithContext(ctx)
	createReq.Body = io.NopCloser(bytes.NewReader(body))
	h.CreateAgent(w, createReq)
}

// insertManagedAgentRow writes the managed row of an agent that CreateAgent just
// inserted. It runs inside CreateAgent's transaction and does nothing unless the
// request came through CreateManagedAgent.
func (h *Handler) insertManagedAgentRow(r *http.Request, qtx *db.Queries, agent db.Agent, runtime db.AgentRuntime) error {
	spec, ok := r.Context().Value(managedCreateKey{}).(managedCreate)
	if !ok {
		return nil
	}
	_, err := qtx.CreateManagedAgent(r.Context(), db.CreateManagedAgentParams{
		WorkspaceID: agent.WorkspaceID,
		AgentID:     agent.ID,
		RuntimeID:   runtime.ID,
		FreeTaskCap: spec.FreeTaskCap,
		CreatedBy:   agent.OwnerID,
	})
	return err
}

// managedRuntimeIDs returns the runtimes that back a managed agent in workspaceID.
// It is empty while the flag is off.
func (h *Handler) managedRuntimeIDs(ctx context.Context, workspaceID pgtype.UUID) (map[string]bool, error) {
	ids := map[string]bool{}
	if !h.managedAgentsOn(ctx) {
		return ids, nil
	}
	refs, err := h.Queries.ListManagedAgentRefsByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		ids[uuidToString(ref.RuntimeID)] = true
	}
	return ids, nil
}

// hideManagedRuntimeFields blanks the operator runtime fields a non-operator may
// not read: provider, device info, owner and metadata.
func hideManagedRuntimeFields(resp *AgentRuntimeResponse) {
	view := managedagent.HideRuntime(managedagent.RuntimeView{
		Provider:   resp.Provider,
		DeviceInfo: resp.DeviceInfo,
		OwnerID:    resp.OwnerID,
		Metadata:   resp.Metadata,
	})
	resp.Provider = view.Provider
	resp.DeviceInfo = view.DeviceInfo
	resp.OwnerID = view.OwnerID
	resp.Metadata = view.Metadata
}
