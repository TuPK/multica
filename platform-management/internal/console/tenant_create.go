package console

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// maxTenantNameLength is the longest name a tenant can be given by staff.
const maxTenantNameLength = 120

// createTenant makes an empty tenant with the given name (matrix action
// tenants.create): only system_admin may, and every other role gets the flat
// 404 from the route table. The tenant has no workspace yet.
func (h *Handler) createTenant(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionTenantsCreate); !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxTenantNameLength {
		writeError(w, badRequest("invalid_name", "name must be 1 to 120 characters"))
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	var id string
	err = h.Runner.InTx(r.Context(), func(tx Tx) error {
		created, err := tx.InsertTenant(r.Context(), name, a.ID)
		if err != nil {
			return err
		}
		id = created
		return audit.Record(r.Context(), tx, a.staffEntry(audit.Entry{
			TenantID: id, Action: audit.ActionTenantCreated, TargetType: "tenant", TargetID: id, TargetLabel: name,
		}))
	})
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) {
			writeError(w, apiErr)
			return
		}
		h.fail(w, r, "create tenant", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": name, "status": "active"})
}
