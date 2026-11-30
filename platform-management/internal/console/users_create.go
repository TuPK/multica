package console

import (
	"net/http"
	"strings"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

type createUserBody struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	TenantID string `json:"tenant_id"`
}

// parseNewUserTarget reads the role and tenant of a new account. An empty role
// makes a plain account, which belongs to no tenant; any other role is checked
// exactly as a staff row is.
func parseNewUserTarget(roleText, tenantText string) (staffTarget, *apiError) {
	if strings.TrimSpace(roleText) == "" {
		if strings.TrimSpace(tenantText) != "" {
			return staffTarget{}, badRequest("tenant_not_allowed", "an account without a staff role takes no tenant_id")
		}
		return staffTarget{}, nil
	}
	return validateStaffTarget(roleText, tenantText)
}

func accountExists() *apiError {
	return &apiError{Status: http.StatusConflict, Code: "user_exists", Message: "an account with this email already exists"}
}

// createUser makes an approved account for an email, and gives it a staff row
// when a role is named (matrix action users.create). system_admin may choose any
// role and tenant. An admin may only make an admin of its own tenant; anything
// else is the flat 404 of an object outside its scope. The account and its audit
// row commit together.
func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scopeFor(w, r, staff.ActionUsersCreate)
	if !ok {
		return
	}
	var body createUserBody
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	email, perr := parseEmail(body.Email)
	if perr != nil {
		writeError(w, perr)
		return
	}
	target, perr := parseNewUserTarget(body.Role, body.TenantID)
	if perr != nil {
		writeError(w, perr)
		return
	}
	if !scope.All && (target.Role != staff.RoleAdmin || target.TenantID != scope.TenantID) {
		writeError(w, notFound())
		return
	}
	// The seed names an account after the part of its address before the @.
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}

	var id string
	err = h.Runner.InTx(r.Context(), func(tx Tx) error {
		if err := tenantMustExist(r.Context(), tx, target.TenantID); err != nil {
			return err
		}
		userID, created, err := tx.CreateUser(r.Context(), name, email)
		if err != nil {
			return err
		}
		if !created {
			return accountExists()
		}
		id = userID
		if target.Role != "" {
			inserted, err := tx.InsertStaff(r.Context(), id, string(target.Role), target.TenantID, a.ID)
			if err != nil {
				return err
			}
			if !inserted {
				return alreadyStaff()
			}
		}
		return audit.Record(r.Context(), tx, a.staffEntry(audit.Entry{
			Action:      audit.ActionUserCreated,
			TenantID:    target.TenantID,
			TargetType:  targetUser,
			TargetID:    id,
			TargetLabel: email,
			Detail:      map[string]any{"role": string(target.Role), "tenant_id": target.TenantID},
		}))
	})
	if err != nil {
		h.fail(w, r, "create user", err)
		return
	}
	var role any
	if target.Role != "" {
		role = string(target.Role)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "email": email, "name": name, "role": role, "tenant_id": tenantOrNull(target.TenantID),
	})
}
