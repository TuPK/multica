package console

import (
	"net/http"
	"testing"
)

// Matrix action tenants.create: only system_admin makes a tenant, and the name
// is trimmed and must be 1 to 120 characters. The tenant starts with no workspace.

func TestSystemAdminCreatesAnEmptyTenant(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/tenants", `{"name":"  Acme Corp  "}`)
	wantStatus(t, rec, http.StatusCreated)
	if len(e.store.createdTenants) != 1 || e.store.createdTenants[0] != "Acme Corp" {
		t.Fatalf("created tenants = %v, want [Acme Corp]", e.store.createdTenants)
	}
}

func TestTenantCreateIsSystemAdminOnly(t *testing.T) {
	e := newEnv(t)
	for _, id := range []string{suppID, billID, tadminID} {
		wantUnknownRouteOrNotFound(t, e.do(id, "POST", "/api/platform/tenants", `{"name":"Acme"}`))
	}
	if len(e.store.createdTenants) != 0 {
		t.Fatalf("a non-admin created tenants: %v", e.store.createdTenants)
	}
}

func TestTenantCreateRejectsBlankAndLongNames(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(adminID, "POST", "/api/platform/tenants", `{"name":"   "}`), http.StatusBadRequest, "invalid_name")
	long := make([]byte, 121)
	for i := range long {
		long[i] = 'a'
	}
	wantCode(t, e.do(adminID, "POST", "/api/platform/tenants", `{"name":"`+string(long)+`"}`), http.StatusBadRequest, "invalid_name")
	if len(e.store.createdTenants) != 0 {
		t.Fatalf("invalid names were stored: %v", e.store.createdTenants)
	}
}
