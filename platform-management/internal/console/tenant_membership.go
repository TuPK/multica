package console

import (
	"context"
	"net/http"
	"sort"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/memberrequest"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Tenant membership (spec R6 section 3c.10): a workspace links to one tenant,
// and a user belongs to a tenant through its memberships in the tenant's
// workspaces (D92). Only system_admin may change either link. A move that
// takes an item from another tenant is refused with 409 unless confirm_move is
// set, so the caller sees which tenant it would leave.

// Codes of the 409 answers that name the tenant an item belongs to now.
const (
	codeWorkspaceInOtherTenant = "workspace_in_other_tenant"
	codeUserInOtherTenant      = "user_in_other_tenant"
)

// addedUserRole is the role a user gets when staff add it to a tenant.
const addedUserRole = "member"

// tenantConflict answers 409 with the tenant an item already belongs to.
func tenantConflict(w http.ResponseWriter, code, message string, ref TenantRef) {
	writeJSON(w, http.StatusConflict, map[string]any{
		"error": message, "code": code, "tenant_id": ref.ID, "tenant_name": ref.Name,
	})
}

// requireTenant answers the 404 of an unknown tenant, and reports false, when the
// tenant is outside the scope or does not exist.
func (h *Handler) requireTenant(w http.ResponseWriter, r *http.Request, scope Scope, tenantID string) bool {
	if !tenantVisible(scope, tenantID) {
		writeError(w, notFound())
		return false
	}
	_, found, err := h.Reader.GetTenant(r.Context(), tenantID, AllScope)
	if err != nil {
		h.fail(w, r, "get tenant", err)
		return false
	}
	if !found {
		writeError(w, notFound())
		return false
	}
	return true
}

// relinkResult is what a link change did inside its transaction.
type relinkResult struct {
	// conflict is set, and nothing is written, when the workspace belongs to
	// another tenant and the caller did not confirm the move.
	conflict *TenantRef
	// from is the tenant the link left, "" for a workspace with no link.
	from    string
	changed bool
}

// relinkWorkspace links a workspace to tenantID inside tx and writes its audit
// row. A workspace already linked to another tenant is moved only when confirm
// is set; the link row is deleted and inserted again, so the workspace keeps
// exactly one link.
func relinkWorkspace(ctx context.Context, tx Tx, a actor, workspaceID, tenantID, workspaceName string, confirm bool) (relinkResult, error) {
	from, linked, err := tx.WorkspaceTenantLinkForUpdate(ctx, workspaceID)
	if err != nil {
		return relinkResult{}, err
	}
	if linked && from == tenantID {
		return relinkResult{from: from}, nil
	}
	if linked && !confirm {
		name, _, err := tx.TenantName(ctx, from)
		if err != nil {
			return relinkResult{}, err
		}
		return relinkResult{conflict: &TenantRef{ID: from, Name: name}}, nil
	}
	if linked {
		if err := tx.UnlinkWorkspace(ctx, workspaceID); err != nil {
			return relinkResult{}, err
		}
	}
	if err := tx.LinkWorkspace(ctx, tenantID, workspaceID); err != nil {
		return relinkResult{}, err
	}
	action := audit.ActionTenantWorkspaceAdded
	if linked {
		action = audit.ActionTenantWorkspaceMoved
	}
	if err := audit.Record(ctx, tx, a.staffEntry(audit.Entry{
		WorkspaceID: workspaceID, TenantID: tenantID, Action: action,
		TargetType: targetWorkspace, TargetID: workspaceID, TargetLabel: workspaceName,
		Detail: map[string]any{"from_tenant_id": from, "to_tenant_id": tenantID},
	})); err != nil {
		return relinkResult{}, err
	}
	return relinkResult{from: from, changed: true}, nil
}

// addTenantWorkspace links a workspace to the tenant (TM1). The body names the
// workspace; confirm_move moves it from another tenant.
func (h *Handler) addTenantWorkspace(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scopeFor(w, r, staff.ActionTenantWorkspacesAdd)
	if !ok {
		return
	}
	tenantID, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	if !h.requireTenant(w, r, scope, tenantID) {
		return
	}
	var body struct {
		WorkspaceID string `json:"workspace_id"`
		ConfirmMove bool   `json:"confirm_move"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	wsID, ok := canonicalUUID(body.WorkspaceID)
	if !ok {
		writeError(w, badRequest("invalid_workspace_id", "workspace_id must be a UUID"))
		return
	}
	ws, found, err := h.Reader.GetWorkspace(r.Context(), wsID)
	if err != nil {
		h.fail(w, r, "get workspace", err)
		return
	}
	if !found {
		writeError(w, notFound())
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	var res relinkResult
	err = h.Runner.InTx(r.Context(), func(tx Tx) error {
		var err error
		res, err = relinkWorkspace(r.Context(), tx, a, wsID, tenantID, ws.Name, body.ConfirmMove)
		return err
	})
	if err != nil {
		h.fail(w, r, "link workspace to tenant", err)
		return
	}
	if res.conflict != nil {
		tenantConflict(w, codeWorkspaceInOtherTenant, "the workspace belongs to another tenant; confirm the move to take it", *res.conflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_id": wsID, "tenant_id": tenantID, "changed": res.changed, "moved_from": nullableString(res.from),
	})
}

// removeTenantWorkspace unlinks a workspace from the tenant (TM2). A workspace
// outside the tenant is a 404.
func (h *Handler) removeTenantWorkspace(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scopeFor(w, r, staff.ActionTenantWorkspacesRemove)
	if !ok {
		return
	}
	tenantID, wsID, ok := h.tenantWorkspacePath(w, r, scope)
	if !ok {
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	ws, found, err := h.Reader.GetWorkspace(r.Context(), wsID)
	if err != nil {
		h.fail(w, r, "get workspace", err)
		return
	}
	if !found {
		writeError(w, notFound())
		return
	}
	err = h.Runner.InTx(r.Context(), func(tx Tx) error {
		from, linked, err := tx.WorkspaceTenantLinkForUpdate(r.Context(), wsID)
		if err != nil {
			return err
		}
		if !linked || from != tenantID {
			return notFound()
		}
		if err := tx.UnlinkWorkspace(r.Context(), wsID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, a.staffEntry(audit.Entry{
			WorkspaceID: wsID, TenantID: tenantID, Action: audit.ActionTenantWorkspaceRemoved,
			TargetType: targetWorkspace, TargetID: wsID, TargetLabel: ws.Name,
			Detail: map[string]any{"from_tenant_id": tenantID},
		}))
	})
	if h.failTx(w, r, "remove workspace from tenant", err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace_id": wsID, "tenant_id": tenantID, "removed": true})
}

// moveTenantWorkspace moves a workspace from the tenant to target_tenant_id in
// one transaction (TM3): the link here goes and the link there comes, with one
// audit row.
func (h *Handler) moveTenantWorkspace(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scopeFor(w, r, staff.ActionTenantWorkspacesMove)
	if !ok {
		return
	}
	tenantID, wsID, ok := h.tenantWorkspacePath(w, r, scope)
	if !ok {
		return
	}
	var body struct {
		TargetTenantID string `json:"target_tenant_id"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	targetID, ok := canonicalUUID(body.TargetTenantID)
	if !ok {
		writeError(w, badRequest("invalid_tenant_id", "target_tenant_id must be a UUID"))
		return
	}
	if _, found, err := h.Reader.GetTenant(r.Context(), targetID, AllScope); err != nil {
		h.fail(w, r, "get target tenant", err)
		return
	} else if !found {
		writeError(w, notFound())
		return
	}
	ws, found, err := h.Reader.GetWorkspace(r.Context(), wsID)
	if err != nil {
		h.fail(w, r, "get workspace", err)
		return
	}
	if !found {
		writeError(w, notFound())
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	err = h.Runner.InTx(r.Context(), func(tx Tx) error {
		from, linked, err := tx.WorkspaceTenantLinkForUpdate(r.Context(), wsID)
		if err != nil {
			return err
		}
		if !linked || from != tenantID {
			return notFound()
		}
		if targetID == tenantID {
			return badRequest("same_tenant", "the workspace is already in that tenant")
		}
		_, err = relinkWorkspace(r.Context(), tx, a, wsID, targetID, ws.Name, true)
		return err
	})
	if h.failTx(w, r, "move workspace to tenant", err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace_id": wsID, "from_tenant_id": tenantID, "to_tenant_id": targetID, "moved": true})
}

// tenantWorkspacePath reads the tenant and workspace ids of a tenant workspace
// route and answers the 404 of a tenant outside the scope.
func (h *Handler) tenantWorkspacePath(w http.ResponseWriter, r *http.Request, scope Scope) (string, string, bool) {
	tenantID, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return "", "", false
	}
	wsID, perr := pathID(r, "workspace_id")
	if perr != nil {
		writeError(w, perr)
		return "", "", false
	}
	if !h.requireTenant(w, r, scope, tenantID) {
		return "", "", false
	}
	return tenantID, wsID, true
}

// failTx answers an error of a transaction: an *apiError as itself, anything
// else as fail does. It reports whether it answered.
func (h *Handler) failTx(w http.ResponseWriter, r *http.Request, op string, err error) bool {
	if err == nil {
		return false
	}
	h.fail(w, r, op, err)
	return true
}

// addTenantUser adds a user to the tenant (TM4) by asking Delegora to add it as
// a member of the tenant's first workspace, with the member role. A user that
// belongs to another tenant is refused with 409 unless confirm_move is set; with
// confirm_move the user's memberships in that tenant are queued for removal.
func (h *Handler) addTenantUser(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scopeFor(w, r, staff.ActionTenantUsersAdd)
	if !ok {
		return
	}
	tenantID, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	if !h.requireTenant(w, r, scope, tenantID) {
		return
	}
	var body struct {
		UserID      string `json:"user_id"`
		ConfirmMove bool   `json:"confirm_move"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	userID, ok := canonicalUUID(body.UserID)
	if !ok {
		writeError(w, badRequest("invalid_user_id", "user_id must be a UUID"))
		return
	}
	user, found, err := h.Reader.GetUser(r.Context(), userID)
	if err != nil {
		h.fail(w, r, "get user", err)
		return
	}
	if !found {
		writeError(w, notFound())
		return
	}
	other, inOther, err := h.Reader.UserOtherTenant(r.Context(), userID, tenantID)
	if err != nil {
		h.fail(w, r, "find the user's tenant", err)
		return
	}
	if inOther && !body.ConfirmMove {
		tenantConflict(w, codeUserInOtherTenant, "the user belongs to another tenant; confirm the move to take it", other)
		return
	}
	d, _, err := h.Reader.GetTenant(r.Context(), tenantID, AllScope)
	if err != nil {
		h.fail(w, r, "get tenant", err)
		return
	}
	target, ok := firstWorkspace(d.Workspaces)
	if !ok {
		writeError(w, &apiError{Status: http.StatusConflict, Code: "tenant_has_no_workspace", Message: "the tenant has no workspace to add the user to"})
		return
	}
	// The add comes first: it is the step that can refuse (staff, an inactive
	// workspace, a member already), and nothing is removed before it succeeds.
	by, err := h.memberActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	req, created, err := h.Members.Create(r.Context(), by, target.ID, memberrequest.Input{Email: user.Email, Role: addedUserRole})
	if err != nil {
		h.failMember(w, r, "create member request", err)
		return
	}
	var removals []string
	if inOther {
		removals, err = h.queueLeaveTenant(r, userID, user.Email, other)
		if err != nil {
			h.fail(w, r, "request member removal from the other tenant", err)
			return
		}
	}
	status := http.StatusOK
	if created {
		status = http.StatusAccepted
	}
	writeJSON(w, status, map[string]any{
		"request": toMemberRequestJSON(req), "workspace_id": target.ID,
		"moved_from": nullableString(otherID(inOther, other)), "removal_request_ids": removals,
	})
}

// queueLeaveTenant queues the removal of a user from every workspace it holds in
// the other tenant. An owner there is refused, as deactivate refuses it.
func (h *Handler) queueLeaveTenant(r *http.Request, userID, email string, other TenantRef) ([]string, error) {
	tu, found, err := h.Reader.TenantUser(r.Context(), other.ID, userID)
	if err != nil {
		return nil, err
	}
	if !found {
		return []string{}, nil
	}
	a, err := h.currentActor(r)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(tu.Workspaces))
	for _, m := range tu.Workspaces {
		id, err := h.requestMemberChange(r.Context(), a, other.ID, MemberChange{
			WorkspaceID: m.ID, Kind: memberKindRemove, TargetUserID: userID, Email: email, PreviousRole: m.Role, Role: m.Role,
		})
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// firstWorkspace picks the workspace a user is added to: the oldest of the tenant,
// ties broken by id, so the choice does not depend on the read order.
func firstWorkspace(ws []TenantWorkspace) (TenantWorkspace, bool) {
	if len(ws) == 0 {
		return TenantWorkspace{}, false
	}
	sorted := append([]TenantWorkspace(nil), ws...)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
		}
		return sorted[i].ID < sorted[j].ID
	})
	return sorted[0], true
}

func otherID(found bool, ref TenantRef) string {
	if !found {
		return ""
	}
	return ref.ID
}

// nullableString is a string as JSON, null for "".
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
