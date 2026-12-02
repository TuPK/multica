package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/analytics"
	"github.com/TuPK/multica/server/internal/logger"
	obsmetrics "github.com/TuPK/multica/server/internal/metrics"
	"github.com/TuPK/multica/server/internal/trial"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

type completeOnboardingExpiredRequest struct {
	WorkspaceID string `json:"workspace_id"`
}

// CompleteOnboardingTrialExpired handles POST /api/me/onboarding/complete-expired.
// An account whose trial ended with no paid plan can create a workspace but
// cannot pass the questionnaire, so it would stay at onboarded_at NULL and every
// workspace route would send it back to onboarding. This marks onboarding done
// for that account, and only that account: a running trial, an account with no
// trial, or an account covered by a paid plan is refused (they finish onboarding
// the normal way). The workspace must be one the caller belongs to, so the
// account cannot skip onboarding without having created one.
func (h *Handler) CompleteOnboardingTrialExpired(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	var req completeOnboardingExpiredRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, req.WorkspaceID, "workspace_id")
	if !ok {
		return
	}

	ctx := r.Context()
	user, err := h.Queries.GetUser(ctx, parseUUID(userID))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to complete onboarding")
		return
	}
	// An unknown plan state is not expired here: this route grants something.
	expired := false
	if trial.Ended(user.TrialEndsAt, time.Now()) {
		paid, err := h.Queries.HasPaidWorkspaceMembership(ctx, user.ID)
		if err != nil {
			slog.Warn("complete onboarding (trial expired): paid membership lookup failed", append(logger.RequestAttrs(r), "error", err)...)
			writeError(w, http.StatusInternalServerError, "failed to complete onboarding")
			return
		}
		expired = !paid
	}
	if !expired {
		writeErrorCode(w, http.StatusForbidden, trial.CodeNotExpired, "onboarding can be completed this way only after the trial has ended")
		return
	}

	_, err = h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{
		UserID: user.ID, WorkspaceID: wsUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusForbidden, "not a member of the workspace")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check membership")
		return
	}

	updated, err := h.Queries.MarkUserOnboarded(ctx, user.ID)
	if err != nil {
		slog.Warn("complete onboarding (trial expired): mark user onboarded failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to complete onboarding")
		return
	}
	if !user.OnboardedAt.Valid {
		onboardedAt := ""
		if updated.OnboardedAt.Valid {
			onboardedAt = updated.OnboardedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		obsmetrics.RecordEvent(h.Analytics, h.Metrics, analytics.OnboardingCompleted(
			userID, uuidToString(wsUUID), analytics.OnboardingPathUnknown, onboardedAt, updated.CloudWaitlistEmail.Valid,
		))
	}
	writeJSON(w, http.StatusOK, h.userResponseForRequest(ctx, updated))
}
