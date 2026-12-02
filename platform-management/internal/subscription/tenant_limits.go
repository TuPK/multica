package subscription

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/platformauth"
	"github.com/TuPK/multica/platform-management/internal/staff"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

// TenantWorkspaces reads what a tenant-wide limit override needs: whether the
// tenant exists, its workspaces, and its platform grants.
type TenantWorkspaces interface {
	TenantExists(ctx context.Context, tenantID string) (bool, error)
	WorkspaceIDs(ctx context.Context, tenantID string) ([]string, error)
	// Grants returns the tenant's platform grants, without locking the tenant row.
	Grants(ctx context.Context, tenantID string) (plan.Limits, error)
}

// PgxTenantWorkspaces is the TenantWorkspaces over Postgres.
type PgxTenantWorkspaces struct{ q *db.Queries }

// NewPgxTenantWorkspaces returns a TenantWorkspaces over pool.
func NewPgxTenantWorkspaces(pool db.DBTX) *PgxTenantWorkspaces {
	return &PgxTenantWorkspaces{q: db.New(pool)}
}

// TenantExists implements TenantWorkspaces.
func (p *PgxTenantWorkspaces) TenantExists(ctx context.Context, tenantID string) (bool, error) {
	var id pgtype.UUID
	if err := id.Scan(tenantID); err != nil || !id.Valid {
		return false, nil
	}
	return p.q.TenantExistsForLimits(ctx, id)
}

// WorkspaceIDs implements TenantWorkspaces.
func (p *PgxTenantWorkspaces) WorkspaceIDs(ctx context.Context, tenantID string) ([]string, error) {
	var id pgtype.UUID
	if err := id.Scan(tenantID); err != nil {
		return nil, err
	}
	rows, err := p.q.ListWorkspacesOfTenant(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = uuidText(r)
	}
	return out, nil
}

// Grants implements TenantWorkspaces.
func (p *PgxTenantWorkspaces) Grants(ctx context.Context, tenantID string) (plan.Limits, error) {
	var id pgtype.UUID
	if err := id.Scan(tenantID); err != nil {
		return nil, err
	}
	raw, err := p.q.GetTenantLimitCaps(ctx, id)
	if err != nil {
		return nil, err
	}
	return decodeGrants(raw)
}

// tenantAccess answers whether the signed-in staff member may act on tenantID
// with action: every tenant for a role with All access, its own tenant for a
// role with Own access. Otherwise it writes the 404 of an unknown tenant and
// returns false.
func tenantAccess(w http.ResponseWriter, r *http.Request, tenantID, action string) bool {
	if id, ok := platformauth.IdentityFrom(r.Context()); ok {
		switch staff.Allowed(id.Role, action) {
		case staff.All:
			return true
		case staff.Own:
			if id.TenantID != "" && id.TenantID == tenantID {
				return true
			}
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "not found")
	return false
}

// postTenantLimitOverride sets one gate on the tenant's workspaces, or on the
// subset named in workspace_ids (M40, D97). The tenant must exist; a named
// workspace must belong to it. A tenant admin is bound by the tenant's grant.
func (c *Console) postTenantLimitOverride(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := trust.CanonicalUUID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if !tenantAccess(w, r, tenantID, staff.ActionTenantLimitOverride) {
		return
	}
	var body struct {
		Gate         string   `json:"gate"`
		Value        *int64   `json:"value"`
		WorkspaceIDs []string `json:"workspace_ids"`
		Reason       string   `json:"reason"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		c.fail(w, r, "decode limit override", perr)
		return
	}
	exists, err := c.Tenants.TenantExists(r.Context(), tenantID)
	if err != nil {
		c.fail(w, r, "check tenant", err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	all, err := c.Tenants.WorkspaceIDs(r.Context(), tenantID)
	if err != nil {
		c.fail(w, r, "list tenant workspaces", err)
		return
	}
	targets := all
	if len(body.WorkspaceIDs) > 0 {
		member := map[string]bool{}
		for _, id := range all {
			member[id] = true
		}
		targets = nil
		for _, raw := range body.WorkspaceIDs {
			id, ok := trust.CanonicalUUID(raw)
			if !ok || !member[id] {
				writeFromError(w, &Error{Status: http.StatusBadRequest, Code: CodeWorkspaceNotInTenant, Message: "every workspace_id must belong to the tenant"})
				return
			}
			targets = append(targets, id)
		}
	}
	a, err := c.currentActor(r)
	if err != nil {
		c.fail(w, r, "resolve staff actor", err)
		return
	}
	// The role decides whether a tenant grant binds this write, so a missing
	// identity must refuse the write rather than read as a zero role.
	id, ok := platformauth.IdentityFrom(r.Context())
	if !ok {
		c.fail(w, r, "resolve staff identity", errors.New("no staff identity on the request"))
		return
	}
	err = c.Subscriptions.SetLimitOverride(r.Context(), tenantID, targets,
		LimitOverride{Gate: body.Gate, Value: body.Value}, body.Reason, OverrideActor{ID: a.ID, Label: a.Label, Role: id.Role})
	var serr *Error
	if errors.As(err, &serr) {
		writeFromError(w, serr)
		return
	}
	if err != nil {
		c.fail(w, r, "set limit override", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gate": body.Gate, "workspace_ids": targets})
}

// getTenantLimitCaps returns the platform grants of a tenant (AC130). Every role
// that may read the tenant reads them; a tenant admin reads its own tenant only.
func (c *Console) getTenantLimitCaps(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := trust.CanonicalUUID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if !tenantAccess(w, r, tenantID, staff.ActionTenantsRead) {
		return
	}
	exists, err := c.Tenants.TenantExists(r.Context(), tenantID)
	if err != nil {
		c.fail(w, r, "check tenant", err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	grants, err := c.Tenants.Grants(r.Context(), tenantID)
	if err != nil {
		c.fail(w, r, "read tenant grants", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tenant_id": tenantID, "limit_caps": grantsJSON(grants)})
}

// putTenantLimitCap sets or releases one platform grant of a tenant (AC130).
// Only system_admin reaches it.
func (c *Console) putTenantLimitCap(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := trust.CanonicalUUID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	var body struct {
		Gate   string `json:"gate"`
		Value  *int64 `json:"value"`
		Reason string `json:"reason"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		c.fail(w, r, "decode limit cap", perr)
		return
	}
	exists, err := c.Tenants.TenantExists(r.Context(), tenantID)
	if err != nil {
		c.fail(w, r, "check tenant", err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	a, err := c.currentActor(r)
	if err != nil {
		c.fail(w, r, "resolve staff actor", err)
		return
	}
	grants, err := c.Subscriptions.SetTenantLimitCap(r.Context(), tenantID, body.Gate, body.Value, body.Reason,
		OverrideActor{ID: a.ID, Label: a.Label})
	var serr *Error
	if errors.As(err, &serr) {
		writeFromError(w, serr)
		return
	}
	if err != nil {
		c.fail(w, r, "set tenant limit cap", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tenant_id": tenantID, "gate": body.Gate, "limit_caps": grantsJSON(grants)})
}
