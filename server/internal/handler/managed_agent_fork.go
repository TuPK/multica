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
// What a managed agent hides and refuses follows the managed_agent row, not the
// managed_agents flag: the enqueue trigger (migration 1161) refuses tasks from
// the row alone, so the redaction and the write gate must see the same rows. The
// flag only gates the operator create route.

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

// markManaged sets the managed state of resp from a managedRowFor result. A
// lookup error leaves Managed false, so an ordinary agent is never reported as
// managed, and records that the state is unknown: redaction treats an unknown
// agent as managed, so its fields stay hidden.
func markManaged(resp *AgentResponse, managed bool, err error) {
	resp.Managed = managed
	resp.managedUnknown = err != nil
}

// managedAgentSets returns the managed agent IDs of each workspace that agents
// belong to, one query per workspace. A workspace whose query failed is absent
// from the result and present in failed.
func (h *Handler) managedAgentSets(ctx context.Context, agents []db.Agent) (sets map[pgtype.UUID]map[string]bool, failed map[pgtype.UUID]bool) {
	sets = map[pgtype.UUID]map[string]bool{}
	failed = map[pgtype.UUID]bool{}
	for _, a := range agents {
		if _, done := sets[a.WorkspaceID]; done || failed[a.WorkspaceID] {
			continue
		}
		ids, err := h.managedAgentIDs(ctx, a.WorkspaceID)
		if err != nil {
			slog.Warn("managed agent lookup failed; hiding agent fields", "workspace_id", uuidToString(a.WorkspaceID), "error", err)
			failed[a.WorkspaceID] = true
			continue
		}
		sets[a.WorkspaceID] = ids
	}
	return sets, failed
}

// agentToResponses is agentToResponse for several agents. It reads the managed
// rows once per workspace instead of once per agent.
func (h *Handler) agentToResponses(ctx context.Context, agents []db.Agent) []AgentResponse {
	sets, failed := h.managedAgentSets(ctx, agents)
	out := make([]AgentResponse, len(agents))
	for i, a := range agents {
		out[i] = h.agentResponse(a)
		if failed[a.WorkspaceID] {
			markManaged(&out[i], false, errManagedLookupFailed)
			continue
		}
		markManaged(&out[i], sets[a.WorkspaceID][uuidToString(a.ID)], nil)
	}
	return out
}

// agentToResponse builds the response of one agent and marks it managed from the
// agent's managed row. A lookup error is logged and leaves the agent unmarked
// but hidden, see markManaged.
func (h *Handler) agentToResponse(ctx context.Context, a db.Agent) AgentResponse {
	resp := h.agentResponse(a)
	_, managed, err := h.managedRowFor(ctx, a.ID)
	if err != nil {
		slog.Warn("managed agent lookup failed; hiding agent fields", "agent_id", uuidToString(a.ID), "error", err)
	}
	markManaged(&resp, managed, err)
	return resp
}

var errManagedLookupFailed = errors.New("managed agent lookup failed")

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
// is the operator's. A response that is not managed is left alone, and one whose
// managed state is unknown is treated as managed.
func (h *Handler) redactManagedAgentForViewer(r *http.Request, resp *AgentResponse) {
	if !(resp.Managed || resp.managedUnknown) || h.isManagedOperator(r) {
		return
	}
	hideManagedAgentFields(resp)
}

// managedWriteAllowed reports whether the request may change agent, or read the
// configuration the operator set on it (env, MCP bindings). A managed agent
// answers only the operator. A lookup error refuses.
func (h *Handler) managedWriteAllowed(r *http.Request, agent db.Agent) bool {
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
	// A managed agent runs on the operator's runtime. A runtime the customer or
	// nobody owns would put the operator's configuration on the customer's machine.
	if !h.runtimeOwnedByOperator(runtime) {
		writeError(w, http.StatusForbidden, "the runtime must be owned by the managed agent operator")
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

// runtimeOwnedByOperator reports whether the managed agent operator owns rt. A
// runtime nobody owns does not count.
func (h *Handler) runtimeOwnedByOperator(rt db.AgentRuntime) bool {
	return rt.OwnerID.Valid && managedagent.IsOperator(uuidToString(rt.OwnerID), h.cfg.ManagedAgentOperatorUserID)
}

// isManagedCreate reports whether the request is the operator's managed create,
// which CreateManagedAgent marks in the request context.
func isManagedCreate(r *http.Request) bool {
	_, ok := r.Context().Value(managedCreateKey{}).(managedCreate)
	return ok
}

// agentTakesNoPlanSlot reports whether agent is managed, so that restoring it
// does not count against the customer's agents limit. A lookup error reports
// false: the restore is then checked like any other agent.
func (h *Handler) agentTakesNoPlanSlot(ctx context.Context, agent db.Agent) bool {
	_, ok, err := h.managedRowFor(ctx, agent.ID)
	return err == nil && ok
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
func (h *Handler) managedRuntimeIDs(ctx context.Context, workspaceID pgtype.UUID) (map[string]bool, error) {
	ids := map[string]bool{}
	refs, err := h.Queries.ListManagedAgentRefsByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		ids[uuidToString(ref.RuntimeID)] = true
	}
	return ids, nil
}

// managedRuntimeWriteAllowed reports whether the request may change rt. A runtime
// that backs a managed agent is the operator's: edit, delete and access changes
// are the operator's alone. A lookup error refuses. A runtime a managed node
// registered (metadata.managed_node) is refused to everyone.
func (h *Handler) managedRuntimeWriteAllowed(r *http.Request, rt db.AgentRuntime) bool {
	// The runtime of a managed node is the platform's: nobody changes it here,
	// the operator included (the operator's own route is the staff delete).
	if runtimeIsManagedNode(rt) {
		return false
	}
	managed, err := h.managedRuntimeIDs(r.Context(), rt.WorkspaceID)
	if err != nil {
		slog.Warn("managed runtime lookup failed; refusing write", "runtime_id", uuidToString(rt.ID), "error", err)
		return false
	}
	return !managed[uuidToString(rt.ID)] || h.isManagedOperator(r)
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

// maskManagedTaskUsage blanks the model of the usage rows on tasks of managed
// agents for a viewer who is not the operator, then folds the rows of a task that
// differ only by model. It runs after the usage is attached to resp.
func (h *Handler) maskManagedTaskUsage(r *http.Request, workspaceID pgtype.UUID, resp []AgentTaskResponse) error {
	hidden, err := h.hiddenManagedAgentIDs(r, workspaceID)
	if err != nil || len(hidden) == 0 {
		return err
	}
	for i := range resp {
		if !hidden[resp[i].AgentID] {
			continue
		}
		resp[i].Usage = managedagent.MaskModels(resp[i].Usage,
			func(TaskUsageData) bool { return true },
			func(u *TaskUsageData) { u.Model = "" },
			func(u TaskUsageData) string { return u.Provider },
			mergeTaskUsage)
	}
	return nil
}

// mergeTaskUsage adds every counter of src onto dst. A cost or credit total
// stays absent only when neither row has one. The totals are new values, so the
// merged row shares nothing with the rows it came from.
func mergeTaskUsage(dst *TaskUsageData, src TaskUsageData) {
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheWriteTokens += src.CacheWriteTokens
	dst.CostUsdTicks = sumOptional(dst.CostUsdTicks, src.CostUsdTicks)
	dst.CreditsMicros = sumOptional(dst.CreditsMicros, src.CreditsMicros)
}

func sumOptional(a, b *int64) *int64 {
	if a == nil && b == nil {
		return nil
	}
	var total int64
	if a != nil {
		total += *a
	}
	if b != nil {
		total += *b
	}
	return &total
}

// Dispatch reasons for a task the managed enqueue trigger refused. They carry the
// refusal code, so the reason a trigger reports and the code of a direct refusal
// are the same string.
const (
	ReasonManagedAgentPaused             DispatchReasonCode = managedagent.CodeManagedAgentPaused
	ReasonManagedAgentFreeTaskCapReached DispatchReasonCode = managedagent.CodeManagedAgentFreeTaskCapReached
)

// managedRefusalReason returns the dispatch reason of an enqueue refused by the
// managed enqueue trigger, and false for any other error.
func managedRefusalReason(err error) (DispatchReasonCode, bool) {
	code := managedagent.RefusalCode(err)
	return DispatchReasonCode(code), code != ""
}

// managedRefusalCode returns the refusal code of err, or "".
func managedRefusalCode(err error) string {
	return managedagent.RefusalCode(err)
}

// managedRefusalMessage is the English fallback shown next to a refusal code.
func managedRefusalMessage(code DispatchReasonCode) string {
	switch code {
	case ReasonManagedAgentPaused:
		return "this agent is paused"
	case ReasonManagedAgentFreeTaskCapReached:
		return "this agent has used its free tasks for the month"
	default:
		return "the run was blocked"
	}
}

// writeManagedRefusal answers 409 with the refusal code when err is an enqueue
// refusal of the managed trigger, and reports whether it did. The code is in
// both "code" and "reason_code", the field clients of the other dispatch
// refusals read.
func writeManagedRefusal(w http.ResponseWriter, err error) bool {
	code, ok := managedRefusalReason(err)
	if !ok {
		return false
	}
	writeJSON(w, http.StatusConflict, map[string]any{
		"error":       managedRefusalMessage(code),
		"code":        code,
		"reason_code": code,
	})
	return true
}
