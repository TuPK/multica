package console

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/tenantstatus"
)

// Spec R6 section 3c.9 (QT19, M52): a tenant lock is one call for every workspace,
// with the scope of the caller; billing gets the flat 404.

type fakeTenantStatus struct {
	calls []string
	// links is the tenant of each workspace; SetWorkspaces applies only the ids of tenant.
	links map[string]string
	// batches records each SetWorkspaces call as "tenant status ids...".
	batches []string
}

// SetWorkspaces applies the ids linked to the tenant and reports the rest as
// not_in_tenant, as the real service does. Each applied workspace is changed.
func (f *fakeTenantStatus) SetWorkspaces(_ context.Context, _ tenantstatus.Actor, tenant string, ids []string, status, reason string) ([]tenantstatus.ItemResult, error) {
	f.batches = append(f.batches, tenant+" "+status+" "+strings.Join(ids, ","))
	out := make([]tenantstatus.ItemResult, 0, len(ids))
	for _, id := range ids {
		if f.links[id] != tenant {
			out = append(out, tenantstatus.ItemResult{ID: id, Code: tenantstatus.CodeNotInTenant})
			continue
		}
		out = append(out, tenantstatus.ItemResult{ID: id, Changed: true})
	}
	return out, nil
}

func (f *fakeTenantStatus) SetStatus(_ context.Context, by tenantstatus.Actor, tenant, status, reason string) ([]string, error) {
	f.calls = append(f.calls, by.ID+" "+tenant+" "+status+" "+reason)
	return []string{wsID}, nil
}

func TestTenantLockIsScopedToTheCaller(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/tenants/" + tenantID + "/status"
	wantStatus(t, e.do(tadminID, "POST", path, `{"status":"suspended","reason":"abuse"}`), http.StatusOK)
	wantStatus(t, e.do(suppID, "POST", path, `{"status":"read_only","reason":"review"}`), http.StatusOK)
	wantUnknownRouteOrNotFound(t, e.do(tadminID, "POST", "/api/platform/tenants/"+otherTenantID+"/status", `{"status":"suspended","reason":"r"}`))
	wantUnknownRouteOrNotFound(t, e.do(billID, "POST", path, `{"status":"suspended","reason":"r"}`))
	if len(e.tstat.calls) != 2 {
		t.Fatalf("status calls = %v", e.tstat.calls)
	}
}

func TestTenantLockRejectsPendingDeletionAndNoReason(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/tenants/" + tenantID + "/status"
	wantCode(t, e.do(adminID, "POST", path, `{"status":"pending_deletion","reason":"r"}`), 400, "invalid_status")
	wantCode(t, e.do(adminID, "POST", path, `{"status":"suspended","reason":""}`), 400, "reason_required")
}
