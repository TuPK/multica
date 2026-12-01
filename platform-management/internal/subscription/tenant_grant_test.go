package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Spec R6 3b.4 and AC130: the platform grants a tenant floors and rooms. A
// tenant admin sets those two gates on the tenant's workspaces, no higher than
// the grant; system_admin and billing are not bound by a grant.

const (
	// tenantAdminUser is a staff admin scoped to limTenant.
	tenantAdminUser = "aaaaaaaa-0000-0000-0000-000000000004"
	// otherTenant is a tenant the tenant admin does not manage.
	otherTenant = "5c000000-0000-0000-0000-000000000009"
)

var (
	tenantAdmin = OverrideActor{ID: tenantAdminUser, Label: "tadmin@example.test", Role: staff.RoleAdmin}
	systemAdmin = OverrideActor{ID: "staff-sys", Label: "root@example.test", Role: staff.RoleSystemAdmin}
)

// grantStore is a fake store with the tenant limit row: grants for limTenant.
func grantStore(t *testing.T, grants plan.Limits) (*Service, *fakeStore) {
	t.Helper()
	svc, store, _ := newService(t)
	store.workspaces[limWSTwo] = "Second"
	store.subs[wsID] = Subscription{WorkspaceID: wsID, PlanKey: "pro", Status: StatusActive, Version: 3, LimitOverrides: plan.Limits{}}
	store.tenantCaps[limTenant] = grants
	return svc, store
}

func wantGrantError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var serr *Error
	if !errors.As(err, &serr) {
		t.Fatalf("err = %v, want an *Error %s", err, code)
	}
	if serr.Status != status || serr.Code != code {
		t.Fatalf("err = %d %s, want %d %s", serr.Status, serr.Code, status, code)
	}
}

func TestTenantAdminSetsFloorsUpToTheGrant(t *testing.T) {
	svc, store := grantStore(t, plan.Limits{plan.GateFloors: ptr(4)})
	err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID},
		LimitOverride{Gate: plan.GateFloors, Value: ptr(4)}, "onboarding", tenantAdmin)
	if err != nil {
		t.Fatalf("SetLimitOverride at the grant: %v", err)
	}
	if v := store.subs[wsID].LimitOverrides[plan.GateFloors]; v == nil || *v != 4 {
		t.Fatalf("floors override = %v, want 4", v)
	}
	if len(store.audits) != 1 || store.audits[0].TenantID != limTenant {
		t.Fatalf("audits = %+v, want one row with the tenant id", store.audits)
	}
}

func TestTenantAdminAboveTheGrantWritesNothing(t *testing.T) {
	svc, store := grantStore(t, plan.Limits{plan.GateRooms: ptr(8)})
	err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID, limWSTwo},
		LimitOverride{Gate: plan.GateRooms, Value: ptr(9)}, "too many", tenantAdmin)
	wantGrantError(t, err, 422, CodeOverGrant)
	var serr *Error
	if !errors.As(err, &serr) || serr.Detail["granted"] != int64(8) {
		t.Fatalf("detail = %+v, want granted 8", serr)
	}
	if store.subs[wsID].LimitOverrides[plan.GateRooms] != nil || len(store.audits) != 0 {
		t.Fatalf("a refused override wrote state: subs=%v audits=%d", store.subs[wsID].LimitOverrides, len(store.audits))
	}
}

func TestTenantAdminWithoutAGrantIsRefused(t *testing.T) {
	svc, store := grantStore(t, plan.Limits{plan.GateFloors: ptr(4)})
	err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID},
		LimitOverride{Gate: plan.GateRooms, Value: ptr(1)}, "no grant", tenantAdmin)
	wantGrantError(t, err, 403, CodeGrantMissing)
	if len(store.audits) != 0 {
		t.Fatal("a refused override audited")
	}
}

func TestTenantAdminCannotSetAGateOutsideFloorsAndRooms(t *testing.T) {
	svc, _ := grantStore(t, plan.Limits{plan.GateAgents: ptr(50), plan.GateFloors: ptr(4)})
	err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID},
		LimitOverride{Gate: plan.GateAgents, Value: ptr(60)}, "agents", tenantAdmin)
	wantGrantError(t, err, 403, CodeGateNotDelegated)
}

func TestTenantAdminReleaseNeedsAGrantToo(t *testing.T) {
	svc, store := grantStore(t, plan.Limits{plan.GateFloors: ptr(4)})
	store.subs[wsID].LimitOverrides[plan.GateFloors] = ptr(2)
	if err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID},
		LimitOverride{Gate: plan.GateFloors, Value: nil}, "release", tenantAdmin); err != nil {
		t.Fatalf("release under a grant: %v", err)
	}
	if _, ok := store.subs[wsID].LimitOverrides[plan.GateFloors]; ok {
		t.Fatal("release left the floors override in place")
	}
	err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID},
		LimitOverride{Gate: plan.GateRooms, Value: nil}, "release without grant", tenantAdmin)
	wantGrantError(t, err, 403, CodeGrantMissing)
}

func TestSystemAdminAndBillingAreNotBoundByAGrant(t *testing.T) {
	billing := OverrideActor{ID: "staff-billing", Label: "billing@example.test", Role: staff.RoleBilling}
	for _, by := range []OverrideActor{systemAdmin, billing} {
		svc, store := grantStore(t, plan.Limits{plan.GateFloors: ptr(4)})
		if err := svc.SetLimitOverride(context.Background(), limTenant, []string{wsID},
			LimitOverride{Gate: plan.GateFloors, Value: ptr(99)}, "platform decision", by); err != nil {
			t.Fatalf("%s above the grant: %v", by.Label, err)
		}
		if v := store.subs[wsID].LimitOverrides[plan.GateFloors]; v == nil || *v != 99 {
			t.Fatalf("%s floors = %v, want 99", by.Label, v)
		}
	}
}

func TestSetTenantLimitCapGrantsAndReleasesWithOneAuditEach(t *testing.T) {
	svc, store := grantStore(t, plan.Limits{})
	got, err := svc.SetTenantLimitCap(context.Background(), limTenant, plan.GateFloors, ptr(24), "business grant", systemAdmin)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if v := got[plan.GateFloors]; v == nil || *v != 24 {
		t.Fatalf("returned caps = %v, want floors 24", got)
	}
	if v := store.tenantCaps[limTenant][plan.GateFloors]; v == nil || *v != 24 {
		t.Fatalf("stored caps = %v, want floors 24", store.tenantCaps[limTenant])
	}
	if len(store.audits) != 1 || store.audits[0].Action != audit.ActionTenantLimitCapChanged || store.audits[0].TenantID != limTenant {
		t.Fatalf("audits = %+v, want one tenant.limit_cap_changed row", store.audits)
	}
	if store.audits[0].Detail["reason"] != "business grant" || store.audits[0].Detail["gate"] != plan.GateFloors {
		t.Fatalf("audit detail = %v", store.audits[0].Detail)
	}

	got, err = svc.SetTenantLimitCap(context.Background(), limTenant, plan.GateFloors, nil, "release grant", systemAdmin)
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, ok := got[plan.GateFloors]; ok || len(store.tenantCaps[limTenant]) != 0 {
		t.Fatalf("after release caps = %v / %v, want none", got, store.tenantCaps[limTenant])
	}
}

func TestSetTenantLimitCapRefusesBadInput(t *testing.T) {
	cases := []struct {
		name   string
		gate   string
		value  *int64
		reason string
		code   string
	}{
		{"a gate that is not delegated", plan.GateAgents, ptr(5), "why", CodeGrantGateInvalid},
		{"a negative value", plan.GateRooms, ptr(-1), "why", CodeLimitValueInvalid},
		{"no reason", plan.GateRooms, ptr(8), " ", CodeReasonRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, store := grantStore(t, plan.Limits{})
			_, err := svc.SetTenantLimitCap(context.Background(), limTenant, tc.gate, tc.value, tc.reason, systemAdmin)
			wantGrantError(t, err, 400, tc.code)
			if len(store.audits) != 0 || len(store.tenantCaps[limTenant]) != 0 {
				t.Fatalf("refused grant wrote state: audits=%d caps=%v", len(store.audits), store.tenantCaps[limTenant])
			}
		})
	}
}

// --- HTTP: the routes and who may call them.

func TestTenantAdminOverrideRouteRefusesAboveTheGrant(t *testing.T) {
	e := newConsoleEnv(t)
	e.tenants.grants[limTenant] = plan.Limits{plan.GateFloors: ptr(4)}
	rec := e.do(tenantAdminUser, "POST", "/api/platform/tenants/"+limTenant+"/limit-overrides",
		`{"gate":"floors","value":5,"reason":"too many floors"}`)
	wantCode(t, rec, http.StatusUnprocessableEntity, CodeOverGrant)
	if len(e.subs.audits) != 0 {
		t.Fatal("a refused override audited")
	}
}

func TestTenantAdminOverrideRouteWithinTheGrantWritesEachWorkspace(t *testing.T) {
	e := newConsoleEnv(t)
	e.tenants.members[limTenant] = []string{wsID}
	e.tenants.grants[limTenant] = plan.Limits{plan.GateRooms: ptr(8)}
	rec := e.do(tenantAdminUser, "POST", "/api/platform/tenants/"+limTenant+"/limit-overrides",
		`{"gate":"rooms","value":6,"reason":"team growth"}`)
	wantStatus(t, rec, http.StatusOK)
	if v := e.subs.subs[wsID].LimitOverrides[plan.GateRooms]; v == nil || *v != 6 {
		t.Fatalf("rooms override = %v, want 6", v)
	}
}

func TestTenantAdminOverrideRouteRefusesAnotherTenantAndOtherGates(t *testing.T) {
	e := newConsoleEnv(t)
	e.tenants.members[otherTenant] = []string{limWSTwo}
	e.tenants.grants[limTenant] = plan.Limits{plan.GateFloors: ptr(4), plan.GateAgents: ptr(9)}
	rec := e.do(tenantAdminUser, "POST", "/api/platform/tenants/"+otherTenant+"/limit-overrides",
		`{"gate":"floors","value":1,"reason":"not mine"}`)
	wantStatus(t, rec, http.StatusNotFound)
	rec = e.do(tenantAdminUser, "POST", "/api/platform/tenants/"+limTenant+"/limit-overrides",
		`{"gate":"agents","value":8,"reason":"agents are not delegated"}`)
	wantCode(t, rec, http.StatusForbidden, CodeGateNotDelegated)
	if len(e.subs.audits) != 0 {
		t.Fatal("a refused override audited")
	}
}

func TestTenantAdminCannotWriteTheGrant(t *testing.T) {
	e := newConsoleEnv(t)
	rec := e.do(tenantAdminUser, "PUT", "/api/platform/tenants/"+limTenant+"/limit-caps",
		`{"gate":"floors","value":24,"reason":"self grant"}`)
	wantStatus(t, rec, http.StatusNotFound)
	if len(e.subs.tenantCaps[limTenant]) != 0 {
		t.Fatalf("a tenant admin wrote the grant: %v", e.subs.tenantCaps[limTenant])
	}
}

func TestSystemAdminWritesTheGrantAndAnyoneInTheTenantReadsIt(t *testing.T) {
	e := newConsoleEnv(t)
	rec := e.do(adminUser, "PUT", "/api/platform/tenants/"+limTenant+"/limit-caps",
		`{"gate":"floors","value":24,"reason":"business account"}`)
	wantStatus(t, rec, http.StatusOK)
	if v := e.subs.tenantCaps[limTenant][plan.GateFloors]; v == nil || *v != 24 {
		t.Fatalf("grant = %v, want floors 24", e.subs.tenantCaps[limTenant])
	}
	rec = e.do(tenantAdminUser, "GET", "/api/platform/tenants/"+limTenant+"/limit-caps", "")
	wantStatus(t, rec, http.StatusOK)
	var body struct {
		LimitCaps map[string]int64 `json:"limit_caps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.LimitCaps[plan.GateFloors] != 24 {
		t.Fatalf("limit_caps = %v, want floors 24", body.LimitCaps)
	}
	rec = e.do(tenantAdminUser, "GET", "/api/platform/tenants/"+otherTenant+"/limit-caps", "")
	wantStatus(t, rec, http.StatusNotFound)
}

func TestSystemAdminPutLimitCapsRefusesABadGate(t *testing.T) {
	e := newConsoleEnv(t)
	rec := e.do(adminUser, "PUT", "/api/platform/tenants/"+limTenant+"/limit-caps",
		`{"gate":"agents","value":5,"reason":"not a grant"}`)
	wantCode(t, rec, http.StatusBadRequest, CodeGrantGateInvalid)
}
