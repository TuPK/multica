package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/service"
)

// GetIssueHandover returns the handover sheet of a request (spec §9.2). It is 404 when profession_packs is off, and
// when the request has neither a flow nor a sign-off, so a request without a sheet reads the same as a missing one.
func (h *Handler) GetIssueHandover(w http.ResponseWriter, r *http.Request) {
	if !h.professionPacksEnabled(w, r) {
		return
	}
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	svc := &service.HandoverService{Queries: h.Queries, Flags: h.FeatureFlags, Now: time.Now}
	sheet, err := svc.Build(r.Context(), issue)
	if errors.Is(err, service.ErrHandoverNotApplicable) {
		writeErrorCode(w, http.StatusNotFound, "handover_not_found", "handover not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to build handover")
		return
	}
	writeJSON(w, http.StatusOK, sheet)
}
