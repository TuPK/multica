package console

import (
	"context"
	"errors"
	"net/http"

	"github.com/TuPK/multica/platform-management/accountguard"
	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/accountcache"
	"github.com/TuPK/multica/platform-management/internal/staff"
	"github.com/TuPK/multica/platform-management/internal/tenantstatus"
	"github.com/TuPK/multica/platform-management/workspacestate"
)

// maxBulkIDs is the most items one bulk status change takes.
const maxBulkIDs = 200

// Targets of a bulk status change.
const (
	bulkTargetWorkspaces = "workspaces"
	bulkTargetUsers      = "users"
)

// Result codes of a bulk item that was not applied. Users use the same
// not_in_tenant and the codes of the single routes: account_locked, user_is_staff.
const (
	bulkCodeNotInTenant = tenantstatus.CodeNotInTenant
	bulkCodeSelfTarget  = "self_target"
	bulkCodeUserStaff   = "user_is_staff"
)

// bulkItem is the outcome of one id of a bulk change. Code is empty when the
// item was applied.
type bulkItem struct {
	ID      string
	Changed bool
	Code    string
}

func bulkItemsJSON(items []bulkItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		m := map[string]any{"id": it.ID, "ok": it.Code == "", "changed": it.Changed}
		if it.Code != "" {
			m["code"] = it.Code
		}
		out = append(out, m)
	}
	return out
}

// bulkTenantStatus sets the status of several workspaces, or several users, of
// one tenant (TM5). Each item is applied or refused on its own and reported in
// results; the batch commits in one transaction with one tenant audit row. The
// status services are the single-item ones: tenantstatus for workspaces and
// applyAccountStatus for users.
func (h *Handler) bulkTenantStatus(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scopeFor(w, r, staff.ActionTenantBulkStatus)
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
		Target string   `json:"target"`
		IDs    []string `json:"ids"`
		Status string   `json:"status"`
		Reason string   `json:"reason"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	ids, perr := canonicalIDs(body.IDs)
	if perr != nil {
		writeError(w, perr)
		return
	}
	reason, perr := cleanReason(body.Reason)
	if perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	switch body.Target {
	case bulkTargetWorkspaces:
		status, perr := parseTenantStatus(body.Status)
		if perr == nil && status == workspacestate.PendingDeletion {
			perr = badRequest("invalid_status", "status must be active, read_only or suspended; deletion has its own route")
		}
		if perr != nil {
			writeError(w, perr)
			return
		}
		results, err := h.TenantStatuses.SetWorkspaces(r.Context(), tenantstatus.Actor{ID: a.ID, Label: a.Email}, tenantID, ids, string(status), reason)
		if err != nil {
			h.fail(w, r, "set workspace statuses", err)
			return
		}
		items := make([]bulkItem, 0, len(results))
		for _, res := range results {
			items = append(items, bulkItem{ID: res.ID, Changed: res.Changed, Code: res.Code})
		}
		writeJSON(w, http.StatusOK, map[string]any{"target": body.Target, "status": string(status), "results": bulkItemsJSON(items)})
	case bulkTargetUsers:
		to, perr := parseAccountStatus(body.Status)
		if perr != nil {
			writeError(w, perr)
			return
		}
		items, err := h.bulkUserStatus(r.Context(), a, tenantID, ids, to, reason)
		if err != nil {
			h.fail(w, r, "set user statuses", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"target": body.Target, "status": string(to), "results": bulkItemsJSON(items)})
	default:
		writeError(w, badRequest("invalid_target", "target must be workspaces or users"))
	}
}

// canonicalIDs checks a batch of ids: at least one, at most maxBulkIDs, each a
// UUID. Duplicates are dropped, keeping the first of each.
func canonicalIDs(in []string) ([]string, *apiError) {
	if len(in) == 0 || len(in) > maxBulkIDs {
		return nil, badRequest("invalid_ids", "ids must hold 1 to 200 UUIDs")
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id, ok := canonicalUUID(raw)
		if !ok {
			return nil, badRequest("invalid_ids", "every id must be a UUID")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// bulkUserStatus applies the account status to each user of the tenant in one
// transaction. A user outside the tenant, a staff member, the caller itself, a
// locked account are reported per item and skipped.
func (h *Handler) bulkUserStatus(ctx context.Context, a actor, tenantID string, ids []string, to accountguard.State, reason string) ([]bulkItem, error) {
	var items []bulkItem
	var changed []string
	err := h.Runner.InTx(ctx, func(tx Tx) error {
		for _, id := range ids {
			if id == a.ID {
				items = append(items, bulkItem{ID: id, Code: bulkCodeSelfTarget})
				continue
			}
			u, found, err := h.Reader.TenantUser(ctx, tenantID, id)
			if err != nil {
				return err
			}
			if !found {
				items = append(items, bulkItem{ID: id, Code: bulkCodeNotInTenant})
				continue
			}
			if u.IsStaff {
				items = append(items, bulkItem{ID: id, Code: bulkCodeUserStaff})
				continue
			}
			moved, err := applyAccountStatus(ctx, tx, a, id, to, reason)
			var apiErr *apiError
			if errors.As(err, &apiErr) {
				items = append(items, bulkItem{ID: id, Code: apiErr.Code})
				continue
			}
			if err != nil {
				return err
			}
			items = append(items, bulkItem{ID: id, Changed: moved})
			if moved {
				changed = append(changed, id)
			}
		}
		return audit.Record(ctx, tx, a.staffEntry(audit.Entry{
			TenantID: tenantID, Action: audit.ActionTenantBulkStatusChanged,
			TargetType: "tenant", TargetID: tenantID,
			Detail: map[string]any{"target": bulkTargetUsers, "status": string(to), "reason": reason, "user_ids": ids, "changed": changed},
		}))
	})
	if err != nil {
		return nil, err
	}
	for _, id := range changed {
		h.afterAccountChange(ctx, id, accountcache.KindStatus)
	}
	return items, nil
}
