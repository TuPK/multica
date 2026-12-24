package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// ProjectWatchResponse is what the project watch knows about a project.
type ProjectWatchResponse struct {
	Enabled bool `json:"enabled"`
	// Acting reports that the server repairs and wakes by itself.
	Acting      bool       `json:"acting"`
	State       string     `json:"state"`
	EvaluatedAt *time.Time `json:"evaluated_at"`
	// MonitoringStopped reports that the last reading is too old to trust.
	MonitoringStopped bool                          `json:"monitoring_stopped"`
	Findings          []ProjectWatchFindingResponse `json:"findings"`
}

// ProjectWatchFindingResponse is one issue that stands still, waits for a person, or runs
// in a way worth a look.
type ProjectWatchFindingResponse struct {
	ID         string `json:"id"`
	IssueID    string `json:"issue_id"`
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Group      string `json:"group"` // stalled, person or warning
	Since      string `json:"since"`
	Behind     int    `json:"behind"` // issues that wait for this one
	HealCount  int32  `json:"heal_count"`
	LeadWakes  int32  `json:"lead_wakes"`
	NextStep   string `json:"next_step"` // platform, lead or person
}

// GetProjectWatch returns why the open work of a project does not move.
func (h *Handler) GetProjectWatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspaceID := h.resolveWorkspaceID(r)
	idUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	project, err := h.Queries.GetProjectInWorkspace(ctx, db.GetProjectInWorkspaceParams{ID: idUUID, WorkspaceID: wsUUID})
	if err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if !h.requireProjectVisible(w, r, workspaceID, project.ID, http.StatusNotFound, "project not found") {
		return
	}
	resp := ProjectWatchResponse{Findings: []ProjectWatchFindingResponse{}}
	if !featureflags.ProjectWatchEnabled(ctx, h.FeatureFlags) {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp.Enabled, resp.Acting = true, featureflags.ProjectWatchActEnabled(ctx, h.FeatureFlags)
	watch, err := h.Queries.GetProjectWatch(ctx, db.GetProjectWatchParams{ProjectID: project.ID, WorkspaceID: wsUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		resp.State = service.ProjectWatchFinished // no agent work yet, so nothing to watch
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project watch")
		return
	}
	resp.State, resp.EvaluatedAt = watch.State, &watch.EvaluatedAt.Time
	// A project that is paused or has no open work is not read any more.
	resp.MonitoringStopped = watch.State != service.ProjectWatchHeld && watch.State != service.ProjectWatchFinished &&
		service.ProjectWatchStopped(watch, time.Now())
	findings, err := h.Queries.ListConfirmedWatchFindings(ctx, db.ListConfirmedWatchFindingsParams{ProjectID: project.ID, WorkspaceID: wsUUID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project watch")
		return
	}
	for _, f := range findings {
		var detail struct {
			State  string `json:"state"`
			Behind int    `json:"behind"`
		}
		if err := json.Unmarshal(f.Detail, &detail); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load project watch")
			return
		}
		group, next := "warning", "person"
		switch detail.State {
		case "stalled":
			group, next = "stalled", "lead"
		case "person":
			group = "person"
		}
		resp.Findings = append(resp.Findings, ProjectWatchFindingResponse{
			ID: uuidToString(f.ID), IssueID: uuidToString(f.IssueID), Identifier: f.IssuePrefix + "-" + strconv.Itoa(int(f.Number)), Title: f.Title,
			Kind: f.Kind, Group: group, Since: f.FirstSeenAt.Time.UTC().Format(time.RFC3339), Behind: detail.Behind,
			HealCount: f.HealCount, LeadWakes: f.LeadWakes, NextStep: next,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}
