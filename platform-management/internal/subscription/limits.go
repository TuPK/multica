package subscription

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Tenant limit overrides (spec R6 section 3b.4, rule 4, D97). One gate is set on
// every workspace of a tenant, or on a subset, in one transaction: a failure on
// any workspace changes none. The override is the same limit_overrides field
// that putSubscription writes for one workspace.
//
// A platform grant (AC130) is the most a tenant admin may set floors and rooms to
// on the tenant's workspaces. It is stored on the tenant row, and only system_admin
// writes it.

// targetTenant is the audit target type of a tenant-level change.
const targetTenant = "tenant"

// Error codes of spec R6 section 3b.4.
const (
	CodeLimitGateInvalid     = "limit_gate_invalid"
	CodeLimitValueInvalid    = "limit_value_invalid"
	CodeReasonRequired       = "reason_required"
	CodeWorkspaceNotInTenant = "workspace_not_in_tenant"
)

// Error codes of the platform grants to a tenant (AC130).
const (
	CodeGrantGateInvalid = "grant_gate_invalid"
	CodeGateNotDelegated = "limit_gate_not_delegated"
	CodeGrantMissing     = "tenant_grant_missing"
	CodeOverGrant        = "limit_over_grant"
)

// LimitOverride sets one gate. A nil Value releases the gate: the plan's limit applies again.
type LimitOverride struct {
	Gate  string
	Value *int64
}

// OverrideActor is the staff member who sets an override or a grant, for the
// audit row. Role decides whether a tenant grant binds the write.
type OverrideActor struct {
	ID    string
	Label string
	Role  staff.Role
}

// checkOverride applies the input rules: a known gate, a non-negative value, and a reason.
func checkOverride(o LimitOverride, reason string) (string, *Error) {
	if !slices.Contains(plan.LimitGates, o.Gate) {
		return "", &Error{Status: http.StatusBadRequest, Code: CodeLimitGateInvalid, Message: "gate is not a plan limit"}
	}
	if o.Value != nil && *o.Value < 0 {
		return "", &Error{Status: http.StatusBadRequest, Code: CodeLimitValueInvalid, Message: "value must not be negative, or null to release the gate"}
	}
	return checkReason(reason)
}

// checkReason trims the reason and requires 1 to 500 characters.
func checkReason(reason string) (string, *Error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 500 {
		return "", &Error{Status: http.StatusBadRequest, Code: CodeReasonRequired, Message: "a reason of 1 to 500 characters is required"}
	}
	return reason, nil
}

// withOverride returns a copy of limits with the gate set, or removed when the
// value is nil.
func withOverride(limits plan.Limits, o LimitOverride) plan.Limits {
	out := plan.Limits{}
	for k, v := range limits {
		out[k] = v
	}
	if o.Value == nil {
		delete(out, o.Gate)
	} else {
		v := *o.Value
		out[o.Gate] = &v
	}
	return out
}

// overrideValue is the gate's override value for the audit row; nil when absent or released.
func overrideValue(limits plan.Limits, gate string) any {
	if v, ok := limits[gate]; ok && v != nil {
		return *v
	}
	return nil
}

// checkGrant applies a tenant grant to an override that a tenant admin writes.
// Only the admin role is bound: system_admin and billing are not. The admin may
// set floors and rooms and no other gate, and only where the platform granted
// the tenant that gate. A value may not exceed the grant; a release (nil) needs
// the grant to exist and does not change the value.
func checkGrant(by OverrideActor, o LimitOverride, grants plan.Limits) *Error {
	if staff.Allowed(by.Role, staff.ActionTenantLimitOverride) != staff.Own {
		return nil
	}
	if !slices.Contains(plan.TenantGrantGates, o.Gate) {
		return &Error{Status: http.StatusForbidden, Code: CodeGateNotDelegated, Message: "a tenant admin may set only floors and rooms"}
	}
	granted := grants[o.Gate]
	if granted == nil {
		return &Error{Status: http.StatusForbidden, Code: CodeGrantMissing, Message: "the platform has not granted this tenant a " + o.Gate + " limit"}
	}
	if o.Value != nil && *o.Value > *granted {
		return &Error{
			Status:  http.StatusUnprocessableEntity,
			Code:    CodeOverGrant,
			Message: "the value is above the " + o.Gate + " limit the platform granted this tenant",
			Detail:  map[string]any{"granted": *granted},
		}
	}
	return nil
}

// SetLimitOverride sets o on each workspace in workspaceIDs, which belong to
// tenantID, in one transaction: one audit row per workspace with the tenant id,
// and the cached policy of the changed workspaces dropped after the commit. A
// workspace with no subscription row gets a free one first (rule 4). A tenant
// admin's write is checked against the tenant's grant under the tenant lock.
func (s *Service) SetLimitOverride(ctx context.Context, tenantID string, workspaceIDs []string, o LimitOverride, reason string, by OverrideActor) error {
	reason, rerr := checkOverride(o, reason)
	if rerr != nil {
		return rerr
	}
	var changed []string
	err := s.runner.InTx(ctx, func(tx Tx) error {
		if staff.Allowed(by.Role, staff.ActionTenantLimitOverride) == staff.Own {
			grants, err := tx.LockTenantCaps(ctx, tenantID)
			if err != nil {
				return err
			}
			if gerr := checkGrant(by, o, grants); gerr != nil {
				return gerr
			}
		}
		var err error
		changed, err = applyLimitOverrides(ctx, tx, tenantID, workspaceIDs, o, reason, by)
		return err
	})
	if err != nil {
		return err
	}
	for _, ws := range changed {
		s.cache.Invalidate(ws)
	}
	return nil
}

// SetTenantLimitCap sets one platform grant of a tenant: the most a tenant admin
// may set the gate to on the tenant's workspaces. A nil value releases the grant.
// It runs in one transaction with its audit row.
func (s *Service) SetTenantLimitCap(ctx context.Context, tenantID, gate string, value *int64, reason string, by OverrideActor) (plan.Limits, error) {
	if !slices.Contains(plan.TenantGrantGates, gate) {
		return nil, &Error{Status: http.StatusBadRequest, Code: CodeGrantGateInvalid, Message: "gate is not a tenant grant"}
	}
	if value != nil && *value < 0 {
		return nil, &Error{Status: http.StatusBadRequest, Code: CodeLimitValueInvalid, Message: "value must not be negative, or null to release the grant"}
	}
	reason, rerr := checkReason(reason)
	if rerr != nil {
		return nil, rerr
	}
	var next plan.Limits
	err := s.runner.InTx(ctx, func(tx Tx) error {
		cur, err := tx.LockTenantCaps(ctx, tenantID)
		if err != nil {
			return err
		}
		next = withOverride(cur, LimitOverride{Gate: gate, Value: value})
		if err := tx.SetTenantCaps(ctx, tenantID, next); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			TenantID: tenantID, ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
			Action: audit.ActionTenantLimitCapChanged, TargetType: targetTenant, TargetID: tenantID,
			Detail: map[string]any{
				"gate": gate, "from": overrideValue(cur, gate), "to": overrideValue(next, gate), "reason": reason,
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return next, nil
}

// SetLimitOverrideIn applies one workspace's override inside the caller's pgx
// transaction, so a quota approval writes its request row and the override
// together (spec R6 section 3c.5, rule 3). It returns the workspace changed; the
// caller drops the cached policy after the commit.
func SetLimitOverrideIn(ctx context.Context, tx pgx.Tx, tenantID, workspaceID string, o LimitOverride, reason string, by OverrideActor) error {
	reason, rerr := checkOverride(o, reason)
	if rerr != nil {
		return rerr
	}
	_, err := applyLimitOverrides(ctx, &pgxTx{q: db.New(tx)}, tenantID, []string{workspaceID}, o, reason, by)
	return err
}

// applyLimitOverrides writes o on each workspace inside tx and returns the
// workspaces written. It does not commit and does not drop caches.
func applyLimitOverrides(ctx context.Context, tx Tx, tenantID string, workspaceIDs []string, o LimitOverride, reason string, by OverrideActor) ([]string, error) {
	var changed []string
	{
		for _, ws := range workspaceIDs {
			name, found, err := tx.WorkspaceName(ctx, ws)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, NotFound()
			}
			current, exists, err := tx.Get(ctx, ws)
			if err != nil {
				return nil, err
			}
			before := current
			if !exists {
				before = baseline(ws)
			}
			next := before
			next.LimitOverrides = withOverride(before.LimitOverrides, o)
			var written Subscription
			if exists {
				written, err = tx.Update(ctx, next)
				if err != nil {
					return nil, err
				}
			} else {
				var ok bool
				written, ok, err = tx.Insert(ctx, next)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, &Error{Status: http.StatusConflict, Code: "concurrent_change",
						Message: "the subscription was changed by someone else; read it again and retry"}
				}
			}
			if err := audit.Record(ctx, tx, audit.Entry{
				WorkspaceID: ws, TenantID: tenantID,
				ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
				Action: audit.ActionSubscriptionLimitOverrideChanged, TargetType: targetWorkspace, TargetID: ws, TargetLabel: name,
				Detail: map[string]any{
					"gate": o.Gate, "from": overrideValue(before.LimitOverrides, o.Gate), "to": overrideValue(next.LimitOverrides, o.Gate),
					"reason": reason, "version": written.Version,
				},
			}); err != nil {
				return nil, err
			}
			changed = append(changed, ws)
		}
	}
	return changed, nil
}

// decodeGrants reads a tenant's grant row. A null or empty row has no grants.
func decodeGrants(raw []byte) (plan.Limits, error) {
	out := plan.Limits{}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	for k, v := range out {
		if v == nil {
			delete(out, k)
		}
	}
	return out, nil
}

// grantsOnly drops the gates without a grant, so the row never stores a null.
func grantsOnly(caps plan.Limits) plan.Limits {
	out := plan.Limits{}
	for k, v := range caps {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

// grantsJSON is a grant row as the console reads it: gate to whole number.
func grantsJSON(caps plan.Limits) map[string]int64 {
	out := map[string]int64{}
	for k, v := range caps {
		if v != nil {
			out[k] = *v
		}
	}
	return out
}
