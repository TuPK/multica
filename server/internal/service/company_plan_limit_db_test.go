package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/entitlement/entitlementtest"
	"github.com/TuPK/multica/server/internal/planlimit"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Database tests for the company gates in the services that make floors and
// seat squads: the Secretary setup, the starter company, and the company import.
// A refusal writes nothing: each write runs in one transaction that a refusal
// rolls back.

// enforceLimit makes the gate enforced at limit for the workspace.
func enforceLimit(ws string, gate entitlement.GateName, limit int64) *entitlementtest.Stub {
	stub := entitlementtest.New()
	l := int(limit)
	stub.Set(uuid.MustParse(ws), gate, entitlement.Decision{
		Gate: entitlement.Gate{Action: entitlement.ActionEnforce, Limit: &l},
	})
	return stub
}

func wantPlanLimitRefusal(t *testing.T, err error, gate entitlement.GateName) {
	t.Helper()
	var reached *planlimit.ReachedError
	if !errors.As(err, &reached) || reached.Gate != gate {
		t.Fatalf("err = %v, want a plan_limit_reached refusal for %s", err, gate)
	}
}

// The Secretary setup creates the Executive floor and squad. A plan with no
// floors refuses the floor and makes nothing.
func TestCompanySetupRefusesTheExecutiveFloorPastTheFloorsLimit(t *testing.T) {
	ke := newKnowledgeEnv(t)
	ctx := context.Background()
	fx := testutil.New(ke.pool, ke.wsID, ke.userID)
	runtimeID := fx.Runtime(t, "Floor limit runtime", testutil.Cols{"provider": "hermes"})
	rt, err := ke.q.GetAgentRuntime(ctx, mustUUID(t, runtimeID))
	if err != nil {
		t.Fatal(err)
	}
	setup := NewCompanySetupService(ke.q, ke.pool)
	setup.Entitlements = enforceLimit(ke.wsID, entitlement.GateFloors, 0)

	_, err = setup.Setup(ctx, CompanySetupInput{
		WorkspaceID: ke.ws, Actor: db.Member{UserID: ke.user}, Runtime: rt,
		SecretaryInstructions: "You are the Secretary.", Timezone: "UTC",
	})
	wantPlanLimitRefusal(t, err, entitlement.GateFloors)
	if floors, _ := ke.q.ListCompanyFloors(ctx, ke.ws); len(floors) != 0 {
		t.Fatalf("floors = %d after a refused setup, want 0", len(floors))
	}
}

// The Executive squad takes a room. A plan with no rooms refuses it, and the
// floor the same call made is rolled back with it.
func TestCompanySetupRefusesTheExecutiveSquadPastTheRoomsLimit(t *testing.T) {
	ke := newKnowledgeEnv(t)
	ctx := context.Background()
	fx := testutil.New(ke.pool, ke.wsID, ke.userID)
	runtimeID := fx.Runtime(t, "Room limit runtime", testutil.Cols{"provider": "hermes"})
	rt, err := ke.q.GetAgentRuntime(ctx, mustUUID(t, runtimeID))
	if err != nil {
		t.Fatal(err)
	}
	setup := NewCompanySetupService(ke.q, ke.pool)
	setup.Entitlements = enforceLimit(ke.wsID, entitlement.GateRooms, 0)

	_, err = setup.Setup(ctx, CompanySetupInput{
		WorkspaceID: ke.ws, Actor: db.Member{UserID: ke.user}, Runtime: rt,
		SecretaryInstructions: "You are the Secretary.", Timezone: "UTC",
	})
	wantPlanLimitRefusal(t, err, entitlement.GateRooms)
	if floors, _ := ke.q.ListCompanyFloors(ctx, ke.ws); len(floors) != 0 {
		t.Fatalf("floors = %d after a refused setup, want 0: the floor must roll back", len(floors))
	}
}

// The starter company stops at the first step that needs a floor past the
// limit. The step fails with the refusal, and no squad is made.
func TestCompanyApplyStopsAtTheFloorsLimit(t *testing.T) {
	e := newCompanyEnv(t)
	e.svc.Entitlements = enforceLimit(e.wsID, entitlement.GateFloors, 1)

	res, err := e.svc.Apply(e.ctx, CompanyApplyInput{
		WorkspaceID: e.ws, ActorUserID: e.user, Runtime: e.rt, Model: "test-model",
		Squads: []string{"market_research"}, Start: CompanyStartLeavePaused,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	failed := failedSteps(res)
	if len(failed) != 1 || !strings.Contains(failed[0].Message, "no room for another floors") {
		t.Fatalf("failed steps = %+v, want one refusal for floors", failed)
	}
	if len(res.Squads) != 0 {
		t.Fatalf("squads made = %d, want 0 after the floors refusal", len(res.Squads))
	}
}

// The starter company seats its squad in a room. With the rooms limit already
// used by the Executive squad, the seat is refused and the squad is not kept.
func TestCompanyApplyStopsAtTheRoomsLimit(t *testing.T) {
	e := newCompanyEnv(t)
	e.svc.Entitlements = enforceLimit(e.wsID, entitlement.GateRooms, 1)

	res, err := e.svc.Apply(e.ctx, CompanyApplyInput{
		WorkspaceID: e.ws, ActorUserID: e.user, Runtime: e.rt, Model: "test-model",
		Squads: []string{"market_research"}, Start: CompanyStartLeavePaused,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	failed := failedSteps(res)
	if len(failed) != 1 || !strings.Contains(failed[0].Message, "no room for another rooms") {
		t.Fatalf("failed steps = %+v, want one refusal for rooms", failed)
	}
	if n := e.count(`SELECT count(*) FROM squad WHERE workspace_id = $1 AND floor_id IS NOT NULL AND archived_at IS NULL`); n != 1 {
		t.Fatalf("seated squads = %d, want only the Executive squad", n)
	}
}

// The import refuses a floor past the limit. The whole import rolls back, so
// the workspace keeps the floors it had.
func TestCompanyImportRefusesFloorsPastTheFloorsLimit(t *testing.T) {
	f, _ := newPrincipalFixture(t)
	ctx := context.Background()
	ws := util.MustParseUUID(f.WorkspaceID)
	doc := CompanyExport{
		SchemaVersion: CompanyExportVersion,
		Floors:        []ExportFloor{{Name: "Import A"}, {Name: "Import B"}},
	}
	opts := ImportOptions{
		ActorID:      util.MustParseUUID(f.UserID),
		RuntimeID:    util.MustParseUUID(f.Runtime(t, "Import floor runtime")),
		Entitlements: enforceLimit(f.WorkspaceID, entitlement.GateFloors, 1),
	}

	_, err := ImportCompany(ctx, f.q, f.Pool, ws, doc, opts)
	wantPlanLimitRefusal(t, err, entitlement.GateFloors)
	if floors, _ := f.q.ListCompanyFloors(ctx, ws); len(floors) != 0 {
		t.Fatalf("floors = %d after a refused import, want 0", len(floors))
	}
}

// The import refuses a seat past the rooms limit: the squad is not seated and
// the import writes nothing.
func TestCompanyImportRefusesASeatPastTheRoomsLimit(t *testing.T) {
	f, _ := newPrincipalFixture(t)
	ctx := context.Background()
	ws := util.MustParseUUID(f.WorkspaceID)
	slot := int32(0)
	doc := CompanyExport{
		SchemaVersion: CompanyExportVersion,
		Floors:        []ExportFloor{{Name: "Import seat floor"}},
		Agents:        []ExportAgent{{Name: "Import leader"}},
		Squads: []ExportSquad{{
			Name: "Import squad", Floor: "Import seat floor", CompanySlot: &slot,
			Leader: "Import leader", Status: ExportSquadActive,
		}},
	}
	opts := ImportOptions{
		ActorID:      util.MustParseUUID(f.UserID),
		RuntimeID:    util.MustParseUUID(f.Runtime(t, "Import room runtime")),
		Entitlements: enforceLimit(f.WorkspaceID, entitlement.GateRooms, 0),
	}

	_, err := ImportCompany(ctx, f.q, f.Pool, ws, doc, opts)
	wantPlanLimitRefusal(t, err, entitlement.GateRooms)
	if squads, _ := f.q.ListSquads(ctx, ws); len(squads) != 0 {
		t.Fatalf("squads = %d after a refused import, want 0", len(squads))
	}
}
