package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	publicapiv1 "github.com/TuPK/multica/server/pkg/publicapi/v1"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// pluginHeldWrite answers an Action API write the effect policy holds for confirmation or
// rehearsal. The held write waits in the Inbox as an intent, and the caller gets 403 that names
// it. After the person approves it, the caller sends the same request again: that retry runs once,
// and the approval is used up. It returns true when the write may run now. The event of the
// request is settled here unless it became the intent's event.
func (h *Handler) pluginHeldWrite(w http.ResponseWriter, r *http.Request, ws pgtype.UUID, target string, eventID pgtype.UUID) bool {
	ctx := r.Context()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		h.finishHeldEvent(ws, eventID, "blocked")
		writeError(w, http.StatusBadRequest, "could not read the request body")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	bodySum := sha256.Sum256(body)
	call := connectedapps.CanonicalCall{Tool: target, Args: map[string]any{
		"method": r.Method, "path": r.URL.Path, "body_sha256": hex.EncodeToString(bodySum[:]),
	}}
	target = truncateEffectTarget(target)
	open, err := h.Queries.GetOpenPluginActionIntent(ctx, db.GetOpenPluginActionIntentParams{
		WorkspaceID: ws, Target: target, EffectClass: connectedapps.EffectWriteInternal, CallSha256: service.CallSHA256(call),
	})
	switch {
	case err == nil && open.State == "approved":
		if n, err := h.Queries.SetEffectIntentOutcome(ctx, db.SetEffectIntentOutcomeParams{State: "executed", ID: open.ID, WorkspaceID: ws}); err == nil && n == 1 {
			return true
		}
		// Used by a concurrent retry: hold this one as a new intent below.
	case err == nil && open.State == "rejected":
		h.finishHeldEvent(ws, eventID, "blocked")
		publicapiv1.WriteProblem(w, r, http.StatusForbidden, "approval_declined", "the person declined this request, so it was not run")
		return false
	case err == nil:
		// Waiting for the person: the same request does not open a second intent.
		h.finishHeldEvent(ws, eventID, "blocked")
		publicapiv1.WriteProblem(w, r, http.StatusForbidden, "approval_required", holdDetail(util.UUIDToString(open.ID)))
		return false
	case !errors.Is(err, pgx.ErrNoRows):
		slog.Error("plugin write: find held action", "error", err)
		h.finishHeldEvent(ws, eventID, "blocked")
		writeError(w, http.StatusInternalServerError, "could not check the held action")
		return false
	}

	if h.durable.Intents == nil {
		h.finishHeldEvent(ws, eventID, "blocked")
		publicapiv1.WriteProblem(w, r, http.StatusForbidden, "approval_required", "this request needs the person's approval before it runs")
		return false
	}
	in := connectedapps.EffectRequest{
		WS:            ws,
		Source:        connectedapps.SourcePluginAction,
		Target:        target,
		Class:         connectedapps.EffectWriteInternal,
		Reversibility: connectedapps.ReversibilityReversible,
		Summary:       "plugin action: " + target,
		Prior:         connectedapps.PolicyAllow,
	}
	id, err := h.durable.Intents.Rehearse(ctx, eventID, in, call, "")
	if err != nil {
		slog.Error("plugin write: hold for approval", "error", err)
		h.finishHeldEvent(ws, eventID, "blocked")
		writeError(w, http.StatusInternalServerError, "could not hold the request for approval")
		return false
	}
	publicapiv1.WriteProblem(w, r, http.StatusForbidden, "approval_required", holdDetail(util.UUIDToString(id)))
	return false
}

// holdDetail tells the caller where the held request waits and what to do after approval.
func holdDetail(intentID string) string {
	return fmt.Sprintf("this request needs the person's approval before it runs. It waits in the Inbox as intent %s; send the same request again after it is approved", intentID)
}

// finishHeldEvent settles the event of a request that did not run.
func (h *Handler) finishHeldEvent(ws, eventID pgtype.UUID, outcome string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.durable.Effects.Finish(ctx, ws, eventID, outcome, nil); err != nil {
		slog.Error("effect settle failed", "error", err, "outcome", outcome)
	}
}
