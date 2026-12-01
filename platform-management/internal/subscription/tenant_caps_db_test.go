package subscription

import (
	"context"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Database tests for the platform grant of a tenant (AC130): the grant is stored
// on the tenant row, read back through the tenant reader, written with its audit
// row, and a tenant admin's override is refused above it without writing.

// newGrantTenant inserts a tenant with no grants and removes it, with its audit
// rows, when the test ends.
func newGrantTenant(t *testing.T) string {
	t.Helper()
	f := newDBFixture(t)
	var id string
	if err := f.pool.QueryRow(context.Background(),
		`INSERT INTO tenant (id, name) VALUES (gen_random_uuid(), $1) RETURNING id::text`,
		"Grant Test "+hexSuffix(t)).Scan(&id); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		f.pool.Exec(bg, `DELETE FROM audit_event WHERE tenant_id = $1`, id)
		f.pool.Exec(bg, `DELETE FROM tenant WHERE id = $1`, id)
	})
	return id
}

func TestTenantGrantIsStoredReadAndAuditedInOneTransaction(t *testing.T) {
	tid := newGrantTenant(t)
	f := newDBFixture(t)
	ctx := context.Background()
	svc := NewService(NewPgxRunner(f.pool), &recordingCache{})
	reader := NewPgxTenantWorkspaces(f.pool)
	sys := OverrideActor{ID: "staff-sys", Label: "root@example.test", Role: staff.RoleSystemAdmin}

	if caps, err := reader.Grants(ctx, tid); err != nil || len(caps) != 0 {
		t.Fatalf("a new tenant grants %v, %v; want none", caps, err)
	}
	if _, err := svc.SetTenantLimitCap(ctx, tid, plan.GateFloors, ptr(24), "business account", sys); err != nil {
		t.Fatalf("grant floors: %v", err)
	}
	if _, err := svc.SetTenantLimitCap(ctx, tid, plan.GateRooms, ptr(144), "business account", sys); err != nil {
		t.Fatalf("grant rooms: %v", err)
	}
	caps, err := reader.Grants(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	if caps[plan.GateFloors] == nil || *caps[plan.GateFloors] != 24 || caps[plan.GateRooms] == nil || *caps[plan.GateRooms] != 144 {
		t.Fatalf("grants = %v, want floors 24 and rooms 144", caps)
	}
	if n := f.count(`SELECT count(*) FROM audit_event WHERE tenant_id = $1 AND action = 'tenant.limit_cap_changed'`, tid); n != 2 {
		t.Fatalf("tenant.limit_cap_changed rows = %d, want 2", n)
	}

	if _, err := svc.SetTenantLimitCap(ctx, tid, plan.GateRooms, nil, "release the rooms grant", sys); err != nil {
		t.Fatalf("release rooms: %v", err)
	}
	caps, err = reader.Grants(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := caps[plan.GateRooms]; ok || caps[plan.GateFloors] == nil {
		t.Fatalf("after release grants = %v, want floors 24 only", caps)
	}
}

func TestTenantAdminOverrideAboveTheGrantIsRefusedOnTheDatabase(t *testing.T) {
	tid := newGrantTenant(t)
	f := newDBFixture(t)
	ctx := context.Background()
	svc := NewService(NewPgxRunner(f.pool), &recordingCache{})
	sys := OverrideActor{ID: "staff-sys", Label: "root@example.test", Role: staff.RoleSystemAdmin}
	admin := OverrideActor{ID: "staff-admin", Label: "tadmin@example.test", Role: staff.RoleAdmin}
	ws := f.workspace(map[string]string{})

	if _, err := svc.SetTenantLimitCap(ctx, tid, plan.GateFloors, ptr(4), "grant", sys); err != nil {
		t.Fatalf("grant: %v", err)
	}
	err := svc.SetLimitOverride(ctx, tid, []string{ws}, LimitOverride{Gate: plan.GateFloors, Value: ptr(5)}, "too many", admin)
	wantGrantError(t, err, 422, CodeOverGrant)
	if n := f.count(`SELECT count(*) FROM workspace_subscription WHERE workspace_id = $1`, ws); n != 0 {
		t.Fatalf("a refused override created the subscription row (%d rows)", n)
	}

	if err := svc.SetLimitOverride(ctx, tid, []string{ws}, LimitOverride{Gate: plan.GateFloors, Value: ptr(4)}, "at the grant", admin); err != nil {
		t.Fatalf("override at the grant: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM workspace_subscription WHERE workspace_id = $1 AND (limit_overrides->>'floors')::int = 4`, ws); n != 1 {
		t.Fatalf("floors override at the grant not stored")
	}
}
