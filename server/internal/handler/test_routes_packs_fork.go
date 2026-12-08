package handler

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/TuPK/multica/server/internal/logger"
	"github.com/TuPK/multica/server/internal/service"
)

// PublishRegulationsForTest serves the registers in the body in place of the catalog's, then runs the register watch
// once at the `now` query parameter (RFC 3339, default the server's time). A profession-pack end-to-end test uses it to
// move a workspace from one register version to the next: the body is a regulations.json document with fake rows
// (P11: no real legal value). Owners and admins only. It exists only when DELEGORA_TEST_ROUTES=1 (runbook phase 4).
//
//	POST /api/test/regulations/publish?now=2026-12-08T10:00:00Z
func (h *Handler) PublishRegulationsForTest(w http.ResponseWriter, r *http.Request) {
	workspaceID := h.resolveWorkspaceID(r)
	if _, ok := h.companyActorFor(w, r, workspaceID); !ok {
		return
	}
	now := time.Now()
	if raw := r.URL.Query().Get("now"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "now must be an RFC 3339 time")
			return
		}
		now = parsed
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "body too large or unreadable")
		return
	}
	regs, err := service.LoadRegulations(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "regulations document is malformed")
		return
	}
	service.SetRegulationsOverride(regs)
	watch := &service.RegulationWatch{Queries: h.Queries, TxStarter: h.TxStarter, Issues: h.IssueService, Flags: h.FeatureFlags}
	if err := watch.Tick(r.Context(), now); err != nil {
		slog.Warn("test regulation watch failed", append(logger.RequestAttrs(r), "error", err, "workspace_id", workspaceID)...)
		writeError(w, http.StatusInternalServerError, "regulation watch failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"registers": len(regs)})
}
