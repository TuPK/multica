package console

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/platform-management/audit"
)

// Matrix action users.create: system_admin creates any account, with any role and
// tenant. An admin creates only an admin of its own tenant. A duplicate email
// answers 409 and writes nothing.

func TestSystemAdminCreatesPlainAccountLowercasedWithNameFromEmail(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/users", `{"email":"  New.Person@Example.COM ","name":""}`)
	wantStatus(t, rec, http.StatusCreated)
	m := decode(t, rec)
	if m["email"] != "new.person@example.com" || m["name"] != "new.person" || m["role"] != nil || m["tenant_id"] != nil {
		t.Fatalf("response = %v", m)
	}
	if len(e.store.createdUsers) != 1 || e.store.createdUsers[0].email != "new.person@example.com" || m["id"] != e.store.createdUsers[0].id {
		t.Fatalf("created users = %+v, response id %v", e.store.createdUsers, m["id"])
	}
	if len(e.store.staffRows) != defaultStaffRows {
		t.Fatal("a plain account got a staff row")
	}
	if a := onlyAudit(t, e); a.Action != audit.ActionUserCreated || a.TenantID != "" || a.TargetLabel != "new.person@example.com" {
		t.Fatalf("entry = %+v", a)
	}
}

func TestSystemAdminCreatesAccountInAnyTenantAsAdmin(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/users", `{"email":"owner@example.com","name":"Owner","role":"admin","tenant_id":"`+otherTenantID+`"}`)
	wantStatus(t, rec, http.StatusCreated)
	if r, _ := e.store.activeRole(e.store.createdUsers[0].id); r != "admin" || e.store.activeTenant(e.store.createdUsers[0].id) != otherTenantID {
		t.Fatalf("staff row = %q %q", r, e.store.activeTenant(e.store.createdUsers[0].id))
	}
	if a := onlyAudit(t, e); a.TenantID != otherTenantID || a.Detail["role"] != "admin" {
		t.Fatalf("entry = %+v", a)
	}
}

func TestSystemAdminCreatesAccountWithStaffRoleWithoutTenant(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/users", `{"email":"billing-new@example.com","role":"billing"}`)
	wantStatus(t, rec, http.StatusCreated)
	if m := decode(t, rec); m["role"] != "billing" || m["tenant_id"] != nil {
		t.Fatalf("response = %v", m)
	}
}

func TestAdminCreatesAdminOnlyInItsOwnTenant(t *testing.T) {
	e := newEnv(t)
	rec := e.do(tadminID, "POST", "/api/platform/users", `{"email":"colleague@example.com","role":"admin","tenant_id":"`+tenantID+`"}`)
	wantStatus(t, rec, http.StatusCreated)
	if e.store.activeTenant(e.store.createdUsers[0].id) != tenantID {
		t.Fatalf("staff tenant = %q, want %q", e.store.activeTenant(e.store.createdUsers[0].id), tenantID)
	}

	before := len(e.store.createdUsers)
	for _, body := range []string{
		`{"email":"a@example.com","role":"admin","tenant_id":"` + otherTenantID + `"}`,
		`{"email":"b@example.com"}`,
		`{"email":"c@example.com","role":"support"}`,
		`{"email":"d@example.com","role":"system_admin"}`,
	} {
		wantStatus(t, e.do(tadminID, "POST", "/api/platform/users", body), http.StatusNotFound)
	}
	if len(e.store.createdUsers) != before {
		t.Fatalf("an admin created accounts outside its tenant: %+v", e.store.createdUsers)
	}
}

func TestCreateUserIsNotOpenToSupportOrBilling(t *testing.T) {
	e := newEnv(t)
	for _, id := range []string{suppID, billID} {
		wantUnknownRouteOrNotFound(t, e.do(id, "POST", "/api/platform/users", `{"email":"x@example.com"}`))
	}
	if len(e.store.createdUsers) != 0 {
		t.Fatalf("a non-admin created accounts: %+v", e.store.createdUsers)
	}
}

func TestCreateUserAnExistingEmailIsConflictAndWritesNothing(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/users", `{"email":"`+custMail+`","role":"support"}`)
	wantCode(t, rec, http.StatusConflict, "user_exists")
	if len(e.store.createdUsers) != 0 || len(e.store.audits) != 0 || len(e.store.staffRows) != defaultStaffRows {
		t.Fatal("a duplicate email changed state")
	}
}

func TestCreateUserRejectsBadInput(t *testing.T) {
	e := newEnv(t)
	cases := map[string]struct{ body, code string }{
		"missing email":         {`{"name":"x"}`, "invalid_email"},
		"malformed email":       {`{"email":"not-an-address"}`, "invalid_email"},
		"named address":         {`{"email":"Name <x@example.com>"}`, "invalid_email"},
		"tenant without role":   {`{"email":"x@example.com","tenant_id":"` + tenantID + `"}`, "tenant_not_allowed"},
		"admin without tenant":  {`{"email":"x@example.com","role":"admin"}`, "tenant_required"},
		"unknown role":          {`{"email":"x@example.com","role":"root"}`, "invalid_role"},
		"support with a tenant": {`{"email":"x@example.com","role":"support","tenant_id":"` + tenantID + `"}`, "tenant_not_allowed"},
		"unknown field":         {`{"email":"x@example.com","extra":1}`, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := e.do(adminID, "POST", "/api/platform/users", tc.body)
			if tc.code == "" {
				wantStatus(t, rec, http.StatusBadRequest)
				return
			}
			wantCode(t, rec, http.StatusBadRequest, tc.code)
		})
	}
	if len(e.store.createdUsers) != 0 || len(e.store.audits) != 0 {
		t.Fatal("a refused request changed state")
	}
}
