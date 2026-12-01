package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/trial"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

type extendTrialsRequest struct {
	UserIDs     []string `json:"user_ids"`
	Days        int      `json:"days"`
	WorkspaceID *string  `json:"workspace_id"`
}

type trialExtension struct {
	UserID      string `json:"user_id"`
	TrialEndsAt string `json:"trial_ends_at"`
	// NewTrial is true when the account had no trial and this request started one.
	NewTrial bool `json:"new_trial"`
}

type extendTrialsResponse struct {
	// Updated lists the accounts whose trial was extended, with the new end.
	Updated []trialExtension `json:"updated"`
	// Skipped lists the requested ids that match no account.
	Skipped []string `json:"skipped"`
}

// ExtendUserTrials handles POST /api/trial-extensions. It adds days to the trial
// of each listed account, and starts a trial of that length for an account that
// has none. Package trial decides who may do it.
func (h *Handler) ExtendUserTrials(w http.ResponseWriter, r *http.Request) {
	actor, err := util.ParseUUID(requestUserID(r))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	var req extendTrialsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.UserIDs) == 0 || len(req.UserIDs) > trial.MaxExtensionUsers {
		writeError(w, http.StatusBadRequest, "user_ids must hold 1 to 100 accounts")
		return
	}
	if req.Days < 1 || req.Days > trial.MaxExtensionDays {
		writeError(w, http.StatusBadRequest, "days must be between 1 and 365")
		return
	}
	userIDs, err := trial.ParseUserIDs(req.UserIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, "user_ids must hold account ids")
		return
	}

	ctx := r.Context()
	isAdmin, err := h.Queries.IsPlatformSystemAdmin(ctx, actor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check permission")
		return
	}
	c := trial.ExtensionCase{SystemAdmin: isAdmin}
	if !isAdmin && req.WorkspaceID != nil {
		var status int
		var msg string
		c, status, msg = h.trialExtensionCase(ctx, actor, *req.WorkspaceID, userIDs)
		if status != 0 {
			writeError(w, status, msg)
			return
		}
	}
	if status, code, refused := trial.ExtensionRefusal(c); refused {
		writeErrorCode(w, status, code, trial.Message(code))
		return
	}

	rows, err := h.Queries.ExtendUserTrials(ctx, db.ExtendUserTrialsParams{
		Days: int32(req.Days), UserIds: userIDs,
	})
	if err != nil {
		slog.Error("extend user trials failed", "error", err, "actor", uuidToString(actor))
		writeError(w, http.StatusInternalServerError, "failed to extend trials")
		return
	}
	resp := extendTrialsResponse{Updated: make([]trialExtension, 0, len(rows)), Skipped: []string{}}
	extended := make(map[string]bool, len(rows))
	for _, row := range rows {
		id := uuidToString(row.ID)
		extended[id] = true
		resp.Updated = append(resp.Updated, trialExtension{UserID: id, TrialEndsAt: timestampToString(row.TrialEndsAt), NewTrial: row.NewTrial})
	}
	// Compare the canonical ids, so an upper-case id in the request still matches its row.
	for _, id := range userIDs {
		if canonical := uuidToString(id); !extended[canonical] {
			resp.Skipped = append(resp.Skipped, canonical)
		}
	}
	slog.Info("user trials extended", "actor", uuidToString(actor), "updated", len(resp.Updated), "days", req.Days)
	writeJSON(w, http.StatusOK, resp)
}

// trialExtensionCase reads the actor's role in the workspace and, for an owner or
// admin, whether the workspace is a verified business account and holds every
// target. It returns the facts only; trial.ExtensionRefusal decides. A non-zero
// status with a message is a lookup failure or a malformed workspace_id.
func (h *Handler) trialExtensionCase(ctx context.Context, actor pgtype.UUID, workspaceID string, userIDs []pgtype.UUID) (trial.ExtensionCase, int, string) {
	c := trial.ExtensionCase{WorkspaceGiven: true}
	wsID, err := util.ParseUUID(workspaceID)
	if err != nil {
		return c, http.StatusBadRequest, "invalid workspace_id"
	}
	member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{
		UserID: actor, WorkspaceID: wsID,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return c, http.StatusInternalServerError, "failed to check membership"
	default:
		c.ActorRole = member.Role
	}
	if c.ActorRole != "owner" && c.ActorRole != "admin" {
		return c, 0, ""
	}
	c.BusinessVerified, err = h.Queries.IsVerifiedBusinessWorkspace(ctx, wsID)
	if err != nil {
		return c, http.StatusInternalServerError, "failed to check the account kind"
	}
	if !c.BusinessVerified {
		return c, 0, ""
	}
	members, err := h.Queries.ListWorkspaceMemberUserIDs(ctx, db.ListWorkspaceMemberUserIDsParams{
		WorkspaceID: wsID, UserIds: userIDs,
	})
	if err != nil {
		return c, http.StatusInternalServerError, "failed to check members"
	}
	c.AllTargetsMembers = len(members) == len(userIDs)
	return c, 0, ""
}

// applyTrialState fills the trial fields of the account's own profile response.
// trial_expired is true only when the trial has ended and no workspace of the
// account is on a paid plan, the same rule the gate uses.
func (h *Handler) applyTrialState(ctx context.Context, resp *UserResponse, u db.User) {
	if u.TrialEndsAt.Valid {
		end := timestampToString(u.TrialEndsAt)
		resp.TrialEndsAt = &end
	}
	if !trial.Ended(u.TrialEndsAt, time.Now()) {
		return
	}
	paid, err := h.Queries.HasPaidWorkspaceMembership(ctx, u.ID)
	if err != nil {
		// Fail closed like the gate: an unknown plan state counts as expired.
		slog.Warn("failed to check paid membership", "user_id", uuidToString(u.ID), "error", err)
		resp.TrialExpired = true
		return
	}
	resp.TrialExpired = !paid
}
