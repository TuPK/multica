package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/cloudruntime"
	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/logger"
	"github.com/TuPK/multica/server/internal/middleware"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Managed machine. A workspace on a plan that includes one has a machine run by
// the platform: one container that runs the daemon. The Fleet service owns the
// machine's whole life (create, start, stop, remove); this server only asks for
// it. The asking is idempotent: the Fleet keeps one machine per workspace and
// answers a second create with the machine that exists, so the server needs no
// lock of its own.

// Statuses of the ensure response.
const (
	managedMachineRunning     = "running"
	managedMachinePreparing   = "preparing"
	managedMachineUnavailable = "unavailable"
	managedMachineFailed      = "failed"
)

// Reasons of an unavailable answer. The reason is a code for the client, never
// the Fleet's own text.
const (
	managedMachineReasonCapReached    = "cap_reached"
	managedMachineReasonNotEntitled   = "not_entitled"
	managedMachineReasonNotConfigured = "not_configured"
	managedMachineReasonFleet         = "fleet_unavailable"
)

// managedNodeMetadataKey marks a runtime that a managed node registered.
const managedNodeMetadataKey = "managed_node"

// maxManagedMachineFleetBody bounds how much of the Fleet's answer is read.
const maxManagedMachineFleetBody = 64 << 10

// ManagedMachineResponse is the body of POST /api/managed-machine/ensure.
// Reason is empty unless there is something to say, and always present.
type ManagedMachineResponse struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// managedMachineStatus maps a Fleet node status to the status the user sees.
// A machine that is stopped or stopping is "preparing": the Fleet starts it
// when work is queued. A status this server does not know is not a state of the
// node as far as the user can tell, so it reads as unavailable.
func managedMachineStatus(nodeStatus string) (status, reason string) {
	switch nodeStatus {
	case "running":
		return managedMachineRunning, ""
	case "pending", "launching", "stopped", "stopping":
		return managedMachinePreparing, nodeStatus
	case "failed", "terminating":
		return managedMachineFailed, nodeStatus
	}
	return managedMachineUnavailable, managedMachineReasonFleet
}

// EnsureManagedMachine handles POST /api/managed-machine/ensure: it asks the
// Fleet for the machine of the caller's workspace and reports its state. It is
// a user route, not a node route. While the managed_machine flag is off it
// answers 404 and asks for nothing; a machine that exists is left alone.
func (h *Handler) EnsureManagedMachine(w http.ResponseWriter, r *http.Request) {
	if !featureflags.ManagedMachineEnabled(r.Context(), h.FeatureFlags) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	workspaceID, err := uuid.Parse(h.resolveWorkspaceID(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid workspace")
		return
	}
	if !entitlement.ManagedMachineEntitled(r.Context(), h.Entitlements, workspaceID) {
		writeManagedMachine(w, managedMachineUnavailable, managedMachineReasonNotEntitled)
		return
	}
	if h.CloudRuntime == nil || !h.CloudRuntime.Enabled() {
		writeManagedMachine(w, managedMachineUnavailable, managedMachineReasonNotConfigured)
		return
	}

	// One Fleet request per call. workspace_id is required by the Fleet.
	body, _ := json.Marshal(map[string]string{"workspace_id": workspaceID.String()})
	resp, err := h.CloudRuntime.Do(r.Context(), cloudruntime.Request{
		Method:    http.MethodPost,
		Path:      "/api/v1/nodes",
		Query:     url.Values{},
		Body:      body,
		UserID:    userID,
		RequestID: cloudRuntimeRequestID(r),
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		slog.Warn("managed machine: fleet request failed", append(logger.RequestAttrs(r), "error", err)...)
		writeManagedMachine(w, managedMachineUnavailable, managedMachineReasonFleet)
		return
	}

	status, reason, forbidden := readManagedMachineFleetReply(resp)
	if forbidden {
		writeError(w, http.StatusForbidden, "only an owner or admin of the workspace can set up its machine")
		return
	}
	writeManagedMachine(w, status, reason)
}

// readManagedMachineFleetReply turns the Fleet's answer to a create request
// into the response status and reason. forbidden is true when the Fleet refused
// the caller; the caller then answers 403.
func readManagedMachineFleetReply(resp *cloudruntime.Response) (status, reason string, forbidden bool) {
	if resp == nil {
		return managedMachineUnavailable, managedMachineReasonFleet, false
	}
	raw := resp.Body
	if len(raw) > maxManagedMachineFleetBody {
		raw = raw[:maxManagedMachineFleetBody]
	}
	if resp.StatusCode == http.StatusForbidden {
		return "", "", true
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var failure struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &failure)
		switch failure.Code {
		case managedMachineReasonCapReached:
			return managedMachineUnavailable, managedMachineReasonCapReached, false
		case managedMachineReasonNotEntitled:
			return managedMachineUnavailable, managedMachineReasonNotEntitled, false
		}
		return managedMachineUnavailable, managedMachineReasonFleet, false
	}
	var node struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &node); err != nil {
		return managedMachineUnavailable, managedMachineReasonFleet, false
	}
	status, reason = managedMachineStatus(node.Status)
	return status, reason, false
}

func writeManagedMachine(w http.ResponseWriter, status, reason string) {
	writeJSON(w, http.StatusOK, ManagedMachineResponse{Status: status, Reason: reason})
}

// isManagedNodeRequest reports whether the request is authenticated by the
// token of a managed node.
func isManagedNodeRequest(r *http.Request) bool {
	return middleware.DaemonAuthPathFromContext(r.Context()) == middleware.DaemonAuthPathCloudPAT
}

// managedNodeMetadata marks the metadata a managed node registers a runtime
// with. Any other caller's metadata is returned as it is.
func managedNodeMetadata(r *http.Request, metadata map[string]any) map[string]any {
	if isManagedNodeRequest(r) {
		metadata[managedNodeMetadataKey] = true
	}
	return metadata
}

// runtimeIsManagedNode reports whether rt was registered by a managed node.
func runtimeIsManagedNode(rt db.AgentRuntime) bool {
	if len(rt.Metadata) == 0 {
		return false
	}
	var m map[string]any
	if err := json.Unmarshal(rt.Metadata, &m); err != nil {
		return false
	}
	marked, _ := m[managedNodeMetadataKey].(bool)
	return marked
}

// shareManagedNodeRuntime shares the runtime a managed node registered with
// every member of the workspace. It is a no-op for any other caller. The
// runtime is the platform's, so no member's consent is at stake: the owner on
// the row is whoever created the machine.
func shareManagedNodeRuntime(ctx context.Context, r *http.Request, q *db.Queries, rt db.AgentRuntime) (db.AgentRuntime, error) {
	if !isManagedNodeRequest(r) || (rt.Visibility == "public" && len(rt.SharedWith) == 0) {
		return rt, nil
	}
	return q.UpdateAgentRuntimeVisibility(ctx, db.UpdateAgentRuntimeVisibilityParams{
		ID:         rt.ID,
		Visibility: "public",
		SharedWith: []pgtype.UUID{},
	})
}
