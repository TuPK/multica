package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/zalo"
	"github.com/TuPK/multica/server/internal/workspaceguard"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// ZaloChannel is what the Zalo handlers need. It is nil on the Handler unless
// DELEGORA_ZALO_SECRET_KEY is set, and then the Zalo routes are not registered
// (cmd/server/router_zalo_fork.go).
type ZaloChannel struct {
	Install  *zalo.InstallService
	Bindings *zalo.BindingTokenService
	// WebhookBaseURL is the public HTTPS origin Zalo can reach, or "" when the
	// deployment has none and installations poll instead.
	WebhookBaseURL string
	// Webhook serves POST /api/zalo/webhook/{installationId}.
	Webhook *zalo.Webhook
	// Outbound sends the agent's answers back. Started and joined from main.go
	// through startForkZalo and joinForkZalo (cmd/server/router_zalo_fork.go).
	Outbound *zalo.Outbound
	// Notifier sends notices the person did not ask for. Nothing registers it for
	// the brief push: that would let people choose Zalo for briefs, which spec 6
	// does not send over Zalo. The job-notice queue takes it from here.
	Notifier channel.Notifier
}

// zaloOn answers 404 and reports false while the channel is off: the
// zalo_channel flag is off, or no key configured it. A disabled channel does
// not announce itself.
func (h *Handler) zaloOn(w http.ResponseWriter, r *http.Request) bool {
	if h.Zalo == nil || !featureflags.ZaloChannelEnabled(r.Context(), h.FeatureFlags) {
		writeError(w, http.StatusNotFound, "not found")
		return false
	}
	return true
}

// ZaloInstallationResponse is the wire shape of a Zalo installation. The
// encrypted token and the webhook secret are never part of it.
type ZaloInstallationResponse struct {
	ID              string `json:"id"`
	WorkspaceID     string `json:"workspace_id"`
	AgentID         string `json:"agent_id"`
	BotID           string `json:"bot_id"`
	BotName         string `json:"bot_name"`
	Mode            string `json:"mode"`
	InstallerUserID string `json:"installer_user_id"`
	Status          string `json:"status"`
	InstalledAt     string `json:"installed_at"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`

	// Error is a code for why the bot stopped working ("token_rejected" when Zalo
	// refused the token), or empty.
	Error string `json:"error,omitempty"`

	// DeliveryState is "ok" or "error", from the newest job notice tried through
	// this installation ("ok" when none was). LastDeliveryError is that notice's
	// failure with credentials masked; empty unless the state is "error".
	DeliveryState     string `json:"delivery_state"`
	LastDeliveryError string `json:"last_delivery_error"`
}

func zaloInstallationToResponse(row db.ChannelInstallation) ZaloInstallationResponse {
	info := zalo.DecodePublicConfig(row.Config)
	return ZaloInstallationResponse{
		ID:              uuidToString(row.ID),
		WorkspaceID:     uuidToString(row.WorkspaceID),
		AgentID:         uuidToString(row.AgentID),
		BotID:           info.BotID,
		BotName:         info.BotName,
		Mode:            info.Mode,
		InstallerUserID: uuidToString(row.InstallerUserID),
		Status:          row.Status,
		Error:           info.Error,
		InstalledAt:     row.InstalledAt.Time.UTC().Format(time.RFC3339),
		CreatedAt:       row.CreatedAt.Time.UTC().Format(time.RFC3339),
		UpdatedAt:       row.UpdatedAt.Time.UTC().Format(time.RFC3339),
	}
}

// ListZaloInstallations (GET /api/workspaces/{id}/zalo/installations) is
// visible to every member, so the channel page renders for non-admins.
func (h *Handler) ListZaloInstallations(w http.ResponseWriter, r *http.Request) {
	if !h.zaloOn(w, r) {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	if _, ok := h.requireWorkspaceMember(w, r, uuidToString(wsUUID), "workspace not found"); !ok {
		return
	}
	rows, err := h.Zalo.Install.ListByWorkspace(r.Context(), wsUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list zalo installations")
		return
	}
	latest, err := h.Queries.ListLatestJobNoticeDeliveryByInstallation(r.Context(), wsUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list zalo installations")
		return
	}
	byInstallation := make(map[pgtype.UUID]db.ListLatestJobNoticeDeliveryByInstallationRow, len(latest))
	for _, d := range latest {
		byInstallation[d.InstallationID] = d
	}
	out := make([]ZaloInstallationResponse, 0, len(rows))
	for _, row := range rows {
		resp := zaloInstallationToResponse(row)
		resp.DeliveryState = "ok"
		if d, found := byInstallation[row.ID]; found && d.State != "sent" && d.LastError != "" {
			resp.DeliveryState = "error"
			resp.LastDeliveryError = maskBotToken(d.LastError)
		}
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installations":     out,
		"configured":        true,
		"install_supported": true,
	})
}

// RegisterZaloBotRequest is the body of a bot install: the token pasted from
// Zalo Bot Manager.
type RegisterZaloBotRequest struct {
	BotToken string `json:"bot_token"`
}

// RegisterZaloBot (POST /api/workspaces/{id}/zalo/install?agent_id=...)
// installs the workspace's Zalo bot for an agent. Owners and admins only, a
// rule checked here as well as at the router. Nothing is saved unless Zalo
// accepts the token.
func (h *Handler) RegisterZaloBot(w http.ResponseWriter, r *http.Request) {
	if !h.zaloOn(w, r) {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	if _, ok := h.requireWorkspaceRole(w, r, uuidToString(wsUUID), "workspace not found", "owner", "admin"); !ok {
		return
	}
	agentIDStr := strings.TrimSpace(r.URL.Query().Get("agent_id"))
	if agentIDStr == "" {
		writeError(w, http.StatusBadRequest, "agent_id is required")
		return
	}
	agentUUID, ok := parseUUIDOrBadRequest(w, agentIDStr, "agent_id")
	if !ok {
		return
	}
	// A wrong agent_id is a clear 404, and an agent of another workspace is not
	// reachable from here.
	if _, err := h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{ID: agentUUID, WorkspaceID: wsUUID}); err != nil {
		writeError(w, http.StatusNotFound, "agent not found in this workspace")
		return
	}
	initiatorUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	var body RegisterZaloBotRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	row, err := h.Zalo.Install.Register(r.Context(), zalo.RegisterParams{
		WorkspaceID:    wsUUID,
		AgentID:        agentUUID,
		InitiatorID:    initiatorUUID,
		BotToken:       body.BotToken,
		WebhookBaseURL: h.Zalo.WebhookBaseURL,
	})
	if err != nil {
		// Messages are fixed text: no error from the Zalo client is echoed.
		switch {
		case errors.Is(err, zalo.ErrInvalidBotToken):
			writeError(w, http.StatusBadRequest, "this does not look like a Zalo bot token; copy the whole token from Zalo Bot Manager and try again")
		case errors.Is(err, zalo.ErrCredentialsRejected):
			writeError(w, http.StatusBadRequest, "Zalo rejected this bot token; copy a current token from Zalo Bot Manager and try again")
		case errors.Is(err, zalo.ErrCredentialsUnverifiable):
			writeError(w, http.StatusServiceUnavailable, "could not reach Zalo to verify this bot; check the server network and try again. The token was not saved")
		case errors.Is(err, zalo.ErrWebhookRejected):
			writeError(w, http.StatusBadGateway, "Zalo did not accept this server's webhook address; check that the public URL is reachable over HTTPS. The bot was not connected")
		case errors.Is(err, zalo.ErrBotOwnedBySameWorkspace):
			writeError(w, http.StatusConflict, "this Zalo bot is already connected to another agent in this workspace; disconnect it there first")
		case errors.Is(err, zalo.ErrBotOwnedByArchivedAgent):
			writeError(w, http.StatusConflict, "this Zalo bot is connected to an archived agent in this workspace; restore that agent or disconnect its bot first")
		case errors.Is(err, zalo.ErrBotOwnedByAnotherWorkspace):
			writeError(w, http.StatusConflict, "this Zalo bot is already connected to a different workspace; disconnect it there first")
		default:
			writeError(w, http.StatusInternalServerError, "could not save this Zalo bot; something went wrong on the server. The token was not saved")
		}
		return
	}
	writeJSON(w, http.StatusOK, zaloInstallationToResponse(row))
}

// RevokeZaloInstallation (DELETE /api/workspaces/{id}/zalo/installations/{installationId})
// flips the installation to revoked and records the disconnect. Owners and
// admins only. The row stays for audit and chat history stays in Delegora; a
// new install of the bot makes it active again.
func (h *Handler) RevokeZaloInstallation(w http.ResponseWriter, r *http.Request) {
	if !h.zaloOn(w, r) {
		return
	}
	if _, ok := requireUserID(w, r); !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	instUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "installationId"), "installation id")
	if !ok {
		return
	}
	if _, ok := h.requireWorkspaceRole(w, r, uuidToString(wsUUID), "workspace not found", "owner", "admin"); !ok {
		return
	}
	// Workspace-scoped lookup, so one workspace cannot revoke another's
	// installation by guessing its id.
	if _, err := h.Zalo.Install.GetInWorkspace(r.Context(), instUUID, wsUUID); err != nil {
		if errors.Is(err, zalo.ErrInstallationNotFound) {
			writeError(w, http.StatusNotFound, "zalo installation not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load installation")
		return
	}
	if !h.revokeChannelInstallation(w, r, "zalo", wsUUID, instUUID) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RedeemZaloBindingTokenRequest carries the raw token from the bot's "link your
// account" message.
type RedeemZaloBindingTokenRequest struct {
	Token string `json:"token"`
}

// RedeemZaloBindingTokenResponse echoes the bound identifiers so the page can
// confirm without a second fetch.
type RedeemZaloBindingTokenResponse struct {
	WorkspaceID    string `json:"workspace_id"`
	InstallationID string `json:"installation_id"`
	ZaloUserID     string `json:"zalo_user_id"`
}

// RedeemZaloBindingToken (POST /api/zalo/binding/redeem) binds the Zalo user id
// the token carries to the logged-in Delegora user. The person comes from the
// session, never from the token.
func (h *Handler) RedeemZaloBindingToken(w http.ResponseWriter, r *http.Request) {
	if !h.zaloOn(w, r) {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req RedeemZaloBindingTokenRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	redeemed, err := h.Zalo.Bindings.RedeemAndBind(r.Context(), req.Token, userUUID)
	if err != nil {
		switch {
		case errors.Is(err, zalo.ErrBindingTokenInvalid):
			writeError(w, http.StatusGone, "binding token invalid or expired")
		case errors.Is(err, zalo.ErrBindingAlreadyAssigned):
			writeError(w, http.StatusConflict, "this Zalo account is already linked to a different Delegora user")
		case errors.Is(err, zalo.ErrBindingViewerReadOnly):
			writeErrorCode(w, http.StatusForbidden, workspaceguard.CodeViewerReadOnly, workspaceguard.Message(workspaceguard.CodeViewerReadOnly))
		case errors.Is(err, zalo.ErrBindingNotWorkspaceMember):
			writeError(w, http.StatusForbidden, "binding refused (are you a workspace member?)")
		default:
			writeError(w, http.StatusInternalServerError, "failed to redeem token")
		}
		return
	}
	writeJSON(w, http.StatusOK, RedeemZaloBindingTokenResponse{
		WorkspaceID:    uuidToString(redeemed.WorkspaceID),
		InstallationID: uuidToString(redeemed.InstallationID),
		ZaloUserID:     redeemed.ZaloUserID,
	})
}

// botTokenShape matches a Zalo bot token (digits, a colon, a secret), in case one
// reaches a stored error text despite the client's own redaction.
var botTokenShape = regexp.MustCompile(`\d{3,}:[A-Za-z0-9_\-]{8,}`)

func maskBotToken(s string) string {
	return botTokenShape.ReplaceAllString(s, "[token]")
}

// JobNoticePreferenceResponse is a person's job-notice choice in one workspace.
// Linked says whether they have a Zalo chat linked; without one the choice
// cannot be changed.
type JobNoticePreferenceResponse struct {
	Enabled        bool `json:"enabled"`
	IncludeSummary bool `json:"include_summary"`
	Linked         bool `json:"linked"`
}

// JobNoticePreferenceRequest is the body of the PUT. Both fields are required, so
// a client cannot switch one off by leaving the other out.
type JobNoticePreferenceRequest struct {
	Enabled        *bool `json:"enabled"`
	IncludeSummary *bool `json:"include_summary"`
}

// GetJobNoticePreference (GET /api/workspaces/{id}/zalo/job-notice-preference)
// returns the current person's choice; with no saved choice both are on.
func (h *Handler) GetJobNoticePreference(w http.ResponseWriter, r *http.Request) {
	if !h.zaloOn(w, r) {
		return
	}
	userUUID, wsUUID, ok := h.jobNoticeActor(w, r)
	if !ok {
		return
	}
	linked, err := h.Queries.HasActiveZaloBinding(r.Context(), db.HasActiveZaloBindingParams{WorkspaceID: wsUUID, UserID: userUUID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notice preference")
		return
	}
	resp := JobNoticePreferenceResponse{Enabled: true, IncludeSummary: true, Linked: linked}
	pref, err := h.Queries.GetJobNoticePreference(r.Context(), db.GetJobNoticePreferenceParams{WorkspaceID: wsUUID, UserID: userUUID})
	switch {
	case err == nil:
		resp.Enabled, resp.IncludeSummary = pref.Enabled, pref.IncludeSummary
	case !errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusInternalServerError, "failed to load notice preference")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// PutJobNoticePreference (PUT /api/workspaces/{id}/zalo/job-notice-preference)
// saves the current person's choice. Only a member with a linked Zalo chat may.
func (h *Handler) PutJobNoticePreference(w http.ResponseWriter, r *http.Request) {
	if !h.zaloOn(w, r) {
		return
	}
	userUUID, wsUUID, ok := h.jobNoticeActor(w, r)
	if !ok {
		return
	}
	var body JobNoticePreferenceRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Enabled == nil || body.IncludeSummary == nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid_job_notice_preference", "enabled and include_summary are required booleans")
		return
	}
	linked, err := h.Queries.HasActiveZaloBinding(r.Context(), db.HasActiveZaloBindingParams{WorkspaceID: wsUUID, UserID: userUUID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save notice preference")
		return
	}
	if !linked {
		writeErrorCode(w, http.StatusForbidden, "zalo_not_linked", "link your Zalo account before changing notices")
		return
	}
	pref, err := h.Queries.UpsertJobNoticePreference(r.Context(), db.UpsertJobNoticePreferenceParams{
		WorkspaceID: wsUUID, UserID: userUUID, Enabled: *body.Enabled, IncludeSummary: *body.IncludeSummary,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save notice preference")
		return
	}
	writeJSON(w, http.StatusOK, JobNoticePreferenceResponse{Enabled: pref.Enabled, IncludeSummary: pref.IncludeSummary, Linked: true})
}

// jobNoticeActor resolves the signed-in person and the workspace, and requires
// membership. It writes the error response itself.
func (h *Handler) jobNoticeActor(w http.ResponseWriter, r *http.Request) (user, ws pgtype.UUID, ok bool) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return user, ws, false
	}
	ws, ok = parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return user, ws, false
	}
	if _, ok = h.requireWorkspaceMember(w, r, uuidToString(ws), "workspace not found"); !ok {
		return user, ws, false
	}
	user, ok = parseUUIDOrBadRequest(w, userID, "user id")
	return user, ws, ok
}
