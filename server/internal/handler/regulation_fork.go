package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/service"
)

// The regulation registers over HTTP (profession packs, spec 4.3). Members and agents of the workspace read the
// rules a register holds on a day, and a row with the rows it replaces. Every route answers 404 while the
// profession_packs flag is off.

// regulationRegisters is the set of registers served. Tests replace it; production reads the catalog once.
var regulationRegisters = service.Regulations

type regulationRowResponse struct {
	ID            string                    `json:"id"`
	Topic         string                    `json:"topic"`
	Key           *string                   `json:"key"`
	Text          string                    `json:"text"`
	Value         json.RawMessage           `json:"value"`
	Basis         []service.RegulationBasis `json:"basis"`
	EffectiveFrom string                    `json:"effective_from"`
	EffectiveTo   *string                   `json:"effective_to"`
	CheckedAt     string                    `json:"checked_at"`
	Supersedes    []string                  `json:"supersedes"`
	ChangedIn     string                    `json:"changed_in"`
	Status        string                    `json:"status"`
}

type regulationResponse struct {
	ID      string                  `json:"id"`
	Version string                  `json:"version"`
	AsOf    string                  `json:"as_of"`
	At      string                  `json:"at"`
	Rows    []regulationRowResponse `json:"rows"`
}

type regulationRowDetailResponse struct {
	Row        regulationRowResponse   `json:"row"`
	Superseded []regulationRowResponse `json:"superseded"`
}

const regulationDayLayout = "2006-01-02"

func regulationRowView(row service.RegulationRow) regulationRowResponse {
	out := regulationRowResponse{
		ID:            row.ID,
		Topic:         row.Topic,
		Text:          row.Text,
		Value:         row.Value,
		Basis:         row.Basis,
		EffectiveFrom: row.EffectiveFrom.Format(regulationDayLayout),
		CheckedAt:     row.CheckedAt.Format(regulationDayLayout),
		Supersedes:    row.Supersedes,
		ChangedIn:     row.ChangedIn,
		Status:        row.Status,
	}
	if row.Key != "" {
		key := row.Key
		out.Key = &key
	}
	if row.EffectiveTo != nil {
		to := row.EffectiveTo.Format(regulationDayLayout)
		out.EffectiveTo = &to
	}
	if out.Basis == nil {
		out.Basis = []service.RegulationBasis{}
	}
	if out.Supersedes == nil {
		out.Supersedes = []string{}
	}
	return out
}

// professionPacksEnabled answers 404 for the caller and reports false while profession_packs is off.
func (h *Handler) professionPacksEnabled(w http.ResponseWriter, r *http.Request) bool {
	if h.FeatureFlags == nil || !featureflags.ProfessionPacksEnabled(r.Context(), h.FeatureFlags) {
		writeError(w, http.StatusNotFound, "not found")
		return false
	}
	return true
}

// regulationDay reads the `at` day. Without it, the day is today in the workspace timezone (the quiet-hours zone
// the company keeps, UTC when it is unset or unknown).
func (h *Handler) regulationDay(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	if raw := r.URL.Query().Get("at"); raw != "" {
		day, err := time.Parse(regulationDayLayout, raw)
		if err != nil {
			writeErrorCode(w, http.StatusBadRequest, "regulation_day_invalid", "at must be a day, YYYY-MM-DD")
			return time.Time{}, false
		}
		return day, true
	}
	loc := time.UTC
	wsID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return time.Time{}, false
	}
	if ws, err := h.Queries.GetWorkspace(r.Context(), wsID); err == nil {
		if zone, err := time.LoadLocation(ws.QuietTimezone); err == nil {
			loc = zone
		}
	}
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), true
}

// GetRegulation returns the rows of a register that hold on a day.
func (h *Handler) GetRegulation(w http.ResponseWriter, r *http.Request) {
	if !h.professionPacksEnabled(w, r) {
		return
	}
	reg, ok := regulationRegisters()[chi.URLParam(r, "id")]
	if !ok {
		writeErrorCode(w, http.StatusNotFound, "regulation_not_found", "regulation not found")
		return
	}
	day, ok := h.regulationDay(w, r)
	if !ok {
		return
	}
	held := reg.RowsAt(day)
	rows := make([]regulationRowResponse, 0, len(held))
	for _, row := range held {
		rows = append(rows, regulationRowView(row))
	}
	writeJSON(w, http.StatusOK, regulationResponse{
		ID:      reg.ID,
		Version: reg.Version,
		AsOf:    reg.AsOf.Format(regulationDayLayout),
		At:      day.Format(regulationDayLayout),
		Rows:    rows,
	})
}

// GetRegulationRow returns one row, withdrawn or not, with the rows it supersedes.
func (h *Handler) GetRegulationRow(w http.ResponseWriter, r *http.Request) {
	if !h.professionPacksEnabled(w, r) {
		return
	}
	reg, ok := regulationRegisters()[chi.URLParam(r, "id")]
	if !ok {
		writeErrorCode(w, http.StatusNotFound, "regulation_not_found", "regulation not found")
		return
	}
	row, ok := reg.Row(chi.URLParam(r, "rowId"))
	if !ok {
		writeErrorCode(w, http.StatusNotFound, "regulation_row_not_found", "regulation row not found")
		return
	}
	superseded := make([]regulationRowResponse, 0, len(row.Supersedes))
	for _, code := range row.Supersedes {
		if old, ok := reg.Row(code); ok {
			superseded = append(superseded, regulationRowView(old))
		}
	}
	writeJSON(w, http.StatusOK, regulationRowDetailResponse{Row: regulationRowView(row), Superseded: superseded})
}
