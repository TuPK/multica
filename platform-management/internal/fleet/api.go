package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/TuPK/multica/platform-management/internal/trust"
)

const (
	// maxBodyBytes bounds a node request; the client sends a few short fields.
	maxBodyBytes = 64 * 1024
	// maxVerifyBytes is the 4 KiB cap the Delegora server's verify client states.
	maxVerifyBytes = 4 * 1024
	defaultLimit   = 20
	maxLimit       = 100
)

// NodePatterns are the node routes. Every one needs a user (X-User-ID from a
// trusted peer). The Delegora server also calls reboot and exec; they are not
// part of this API and stay unrouted, so they answer 404.
var NodePatterns = []string{
	"GET /api/v1/nodes",
	"POST /api/v1/nodes",
	"DELETE /api/v1/nodes",
	"POST /api/v1/nodes/start",
	"POST /api/v1/nodes/stop",
	"POST /api/v1/nodes/status",
}

// VerifyPattern is the token verify route. It takes no credential: like
// /api/v1/internal/, it is served on the API listener only, which is internal.
const VerifyPattern = "POST /api/v1/pat/verify"

// APIDeps are the API's dependencies.
type APIDeps struct {
	Store  *Store
	Driver Driver
	// APIURL and GatewayURL are the addresses a machine is given.
	APIURL, GatewayURL string
	// TokenTTL is how long a new node token is valid.
	TokenTTL time.Duration
	// Observer receives how long a create took and why one failed. Nil counts nothing.
	Observer Observer
	Now      func() time.Time
	Log      *slog.Logger
}

// API serves the node routes and the verify route.
type API struct{ APIDeps }

// NewAPI returns the API. A nil Now or Log takes the default.
func NewAPI(d APIDeps) *API {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &API{d}
}

// NodesHandler serves NodePatterns behind requireUser.
func (a *API) NodesHandler(requireUser func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes", a.list)
	mux.HandleFunc("POST /api/v1/nodes", a.create)
	mux.HandleFunc("DELETE /api/v1/nodes", a.remove)
	mux.HandleFunc("POST /api/v1/nodes/start", a.start)
	mux.HandleFunc("POST /api/v1/nodes/stop", a.stop)
	mux.HandleFunc("POST /api/v1/nodes/status", a.status)
	return requireUser(mux)
}

// VerifyHandler serves VerifyPattern.
func (a *API) VerifyHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(VerifyPattern, a.verify)
	return mux
}

// nodeJSON is the shape of CloudRuntimeNode in packages/core/runtimes/cloud-runtime.ts.
type nodeJSON struct {
	ID           string            `json:"id"`
	OwnerID      string            `json:"owner_id"`
	InstanceID   string            `json:"instance_id"`
	Region       string            `json:"region"`
	InstanceType string            `json:"instance_type"`
	ImageID      string            `json:"image_id"`
	SubnetID     string            `json:"subnet_id"`
	Name         string            `json:"name"`
	Status       string            `json:"status"`
	Tags         map[string]string `json:"tags"`
	Metadata     map[string]any    `json:"metadata"`
	CreatedAt    string            `json:"created_at"`
	UpdatedAt    string            `json:"updated_at"`
}

func toJSON(n Node) nodeJSON {
	return nodeJSON{
		ID: n.ID, OwnerID: n.OwnerID, InstanceID: n.InstanceID, Name: n.Name, Status: n.Status,
		Tags: map[string]string{},
		Metadata: map[string]any{
			"workspace_id":   n.WorkspaceID,
			"last_active_at": n.LastActiveAt.UTC().Format(time.RFC3339),
		},
		CreatedAt: n.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: n.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

func (a *API) internalError(w http.ResponseWriter, what string, err error) {
	// The cause can name the database or the host, so it goes to the log only.
	a.Log.Error("fleet: "+what, "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func (a *API) driverError(w http.ResponseWriter, what string, err error) {
	a.Log.Error("fleet: machine host: "+what, "error", err)
	writeError(w, http.StatusBadGateway, "driver_failed", "the machine host could not do this")
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil || json.Unmarshal(body, dst) != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "the body must be a JSON object")
		return false
	}
	return true
}

// canManage reports whether the user is an owner or admin of the workspace; it
// has written the refusal when it returns false.
func (a *API) canManage(w http.ResponseWriter, r *http.Request, workspaceID string) (string, bool) {
	user, _ := trust.UserFrom(r.Context())
	role, member, err := a.Store.Role(r.Context(), workspaceID, user)
	if err != nil {
		a.internalError(w, "read member role", err)
		return "", false
	}
	if !member || (role != "owner" && role != "admin") {
		writeError(w, http.StatusForbidden, "forbidden", "only an owner or admin of the workspace can manage its machine")
		return "", false
	}
	return user, true
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	user, _ := trust.UserFrom(r.Context())
	q := r.URL.Query()
	limit, offset := int64(defaultLimit), int64(0)
	if v := q.Get("limit"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be a positive number")
			return
		}
		limit = min(n, maxLimit)
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "offset must be a number")
			return
		}
		offset = n
	}
	ws := q.Get("workspace_id")
	if ws != "" {
		var ok bool
		if ws, ok = trust.CanonicalUUID(ws); !ok {
			writeError(w, http.StatusBadRequest, "bad_request", "workspace_id must be a UUID")
			return
		}
	}
	nodes, err := a.Store.ListNodes(r.Context(), user, ws, int32(limit), int32(offset))
	if err != nil {
		a.internalError(w, "list nodes", err)
		return
	}
	out := make([]nodeJSON, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, toJSON(n))
	}
	writeJSON(w, http.StatusOK, out)
}

// create makes the workspace's machine, or returns the one it has. The caller
// that inserts the row is the only one that calls the driver.
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Name        string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	ws, ok := trust.CanonicalUUID(req.WorkspaceID)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", "workspace_id must be a UUID")
		return
	}
	user, ok := a.canManage(w, r, ws)
	if !ok {
		return
	}
	ctx := r.Context()
	instanceID, err := NewInstanceID()
	if err != nil {
		a.internalError(w, "make instance id", err)
		return
	}
	node, created, err := a.Store.CreateNode(ctx, ws, user, instanceID, req.Name)
	if err != nil {
		a.internalError(w, "create node", err)
		return
	}
	if !created {
		writeJSON(w, http.StatusOK, toJSON(node))
		return
	}
	begin := a.Now()
	token, err := a.Store.IssueToken(ctx, node.ID, a.Now().Add(a.TokenTTL))
	if err != nil {
		a.provisionFailed(ReportCreateFailed)
		a.fail(ctx, node.ID)
		a.internalError(w, "issue token", err)
		return
	}
	spec := NodeSpec{InstanceID: node.InstanceID, WorkspaceID: ws, Token: token, APIURL: a.APIURL, GatewayURL: a.GatewayURL}
	if err := a.Driver.Create(ctx, spec); err != nil {
		a.provisionFailed(ReportCreateFailed)
		a.fail(ctx, node.ID)
		a.driverError(w, "create", err)
		return
	}
	if a.Observer != nil {
		a.Observer.Provisioned(a.Now().Sub(begin))
	}
	if node, err = a.Store.SetStatus(ctx, node.ID, StatusLaunching); err != nil {
		a.internalError(w, "set status", err)
		return
	}
	writeJSON(w, http.StatusCreated, toJSON(node))
}

func (a *API) provisionFailed(reason string) {
	if a.Observer != nil {
		a.Observer.ProvisionFailed(reason)
	}
}

// fail marks the node failed and revokes its tokens, on a context that outlives
// a caller that has gone.
func (a *API) fail(ctx context.Context, nodeID string) {
	ctx = context.WithoutCancel(ctx)
	if err := a.Store.RevokeTokens(ctx, nodeID); err != nil {
		a.Log.Error("fleet: revoke tokens of a failed node", "error", err)
	}
	if _, err := a.Store.SetStatus(ctx, nodeID, StatusFailed); err != nil {
		a.Log.Error("fleet: mark node failed", "error", err)
	}
}

// target reads {"instance_id"}, finds the node and checks the caller manages
// its workspace. It has written the response when ok is false.
func (a *API) target(w http.ResponseWriter, r *http.Request) (Node, bool) {
	var req struct {
		InstanceID string `json:"instance_id"`
	}
	if !decode(w, r, &req) {
		return Node{}, false
	}
	if req.InstanceID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "instance_id is required")
		return Node{}, false
	}
	node, found, err := a.Store.NodeByInstance(r.Context(), req.InstanceID)
	if err != nil {
		a.internalError(w, "read node", err)
		return Node{}, false
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "no such machine")
		return Node{}, false
	}
	if _, ok := a.canManage(w, r, node.WorkspaceID); !ok {
		return Node{}, false
	}
	return node, true
}

func (a *API) start(w http.ResponseWriter, r *http.Request) {
	node, ok := a.target(w, r)
	if !ok {
		return
	}
	if node.Status == StatusTerminating {
		writeError(w, http.StatusConflict, "conflict", "the machine is being removed")
		return
	}
	if err := a.Driver.Start(r.Context(), node.InstanceID); err != nil {
		a.driverError(w, "start", err)
		return
	}
	a.respondWithStatus(w, r, node.ID, StatusLaunching)
}

func (a *API) stop(w http.ResponseWriter, r *http.Request) {
	node, ok := a.target(w, r)
	if !ok {
		return
	}
	if node.Status == StatusTerminating {
		writeError(w, http.StatusConflict, "conflict", "the machine is being removed")
		return
	}
	if err := a.Driver.Stop(r.Context(), node.InstanceID); err != nil {
		a.driverError(w, "stop", err)
		return
	}
	a.respondWithStatus(w, r, node.ID, StatusStopped)
}

// status refreshes the stored status from the driver. When the driver cannot
// answer, it returns the stored node.
func (a *API) status(w http.ResponseWriter, r *http.Request) {
	node, ok := a.target(w, r)
	if !ok {
		return
	}
	live, err := a.Driver.Status(r.Context(), node.InstanceID)
	if err != nil || !ValidStatus(live) || live == node.Status {
		if err != nil {
			a.Log.Warn("fleet: machine host: status", "error", err)
		}
		writeJSON(w, http.StatusOK, toJSON(node))
		return
	}
	a.respondWithStatus(w, r, node.ID, live)
}

func (a *API) respondWithStatus(w http.ResponseWriter, r *http.Request, nodeID, status string) {
	node, err := a.Store.SetStatus(r.Context(), nodeID, status)
	if err != nil {
		a.internalError(w, "set status", err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(node))
}

// remove revokes the tokens first, so the machine stops being accepted at once,
// then removes the machine keeping its data, then deletes the record.
func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	node, ok := a.target(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := a.Store.RevokeTokens(ctx, node.ID); err != nil {
		a.internalError(w, "revoke tokens", err)
		return
	}
	if _, err := a.Store.SetStatus(ctx, node.ID, StatusTerminating); err != nil {
		a.internalError(w, "set status", err)
		return
	}
	if err := a.Driver.Remove(ctx, node.InstanceID, true); err != nil {
		if _, serr := a.Store.SetStatus(context.WithoutCancel(ctx), node.ID, StatusFailed); serr != nil {
			a.Log.Error("fleet: mark node failed", "error", serr)
		}
		a.driverError(w, "remove", err)
		return
	}
	if err := a.Store.DeleteNode(ctx, node.ID); err != nil {
		a.internalError(w, "delete node", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// verify answers the Delegora server's token check. Every refusal is a 200 with
// valid:false; a body that is not the request is a 400.
func (a *API) verify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxVerifyBytes))
	if err != nil || json.Unmarshal(body, &req) != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "the body must be a JSON object with a token")
		return
	}
	id, reason, err := a.Store.VerifyToken(r.Context(), req.Token, a.Now())
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		a.internalError(w, "verify token", err)
		return
	}
	if reason != "" {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "reason": reason})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid": true, "owner_id": id.OwnerID, "workspace_id": id.WorkspaceID,
		"instance_id": id.InstanceID, "instance_record_id": id.NodeID,
	})
}
