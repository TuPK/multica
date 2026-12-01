package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/entitlement"
	"github.com/TuPK/multica/server/internal/testutil"
)

func planLimitInt(v int) *int { return &v }

// createFloorIn makes a floor in ws through the handler and returns its id.
func createFloorIn(t *testing.T, ws, name string) string {
	t.Helper()
	var floor CompanyFloorResponse
	postFloor(t, ws, name).Want(http.StatusCreated).JSON(&floor)
	return floor.ID
}

// createSquadIn creates a squad in ws through the handler, led by a new agent of
// ws, and returns the squad as the handler answered it.
func createSquadIn(t *testing.T, ws, name string) SquadResponse {
	t.Helper()
	runtime := dbfx.Runtime(t, name+"-runtime", testutil.Cols{"workspace_id": ws})
	leader := dbfx.Agent(t, name+"-leader", runtime, testutil.Cols{"workspace_id": ws})
	var squad SquadResponse
	testutil.Call(t, testHandler.CreateSquad, floorReq("", ws, http.MethodPost, "/api/squads",
		map[string]any{"name": name, "leader_id": leader}, nil)).Want(http.StatusCreated).JSON(&squad)
	return squad
}

// Database tests for the company gates: `floors` counts the company floors of a
// workspace, `rooms` counts the squads seated in a room. A creation past a limit
// is refused with the plan_limit_reached body of spec 10, and nothing is written.
// Each test builds its own workspace, so the counts are its own.

func companyWorkspaceFloors(t *testing.T, ws string) int {
	t.Helper()
	return dbfx.Count(t, `SELECT count(*) FROM company_floor WHERE workspace_id = $1`, ws)
}

func companyWorkspaceSeatedRooms(t *testing.T, ws string) int {
	t.Helper()
	return dbfx.Count(t, `SELECT count(*) FROM squad WHERE workspace_id = $1 AND floor_id IS NOT NULL AND company_slot IS NOT NULL AND archived_at IS NULL`, ws)
}

// planLimitSquad makes a live squad in ws led by a new agent of ws.
func planLimitSquad(t *testing.T, ws, name string) string {
	t.Helper()
	runtime := dbfx.Runtime(t, name+"-runtime", testutil.Cols{"workspace_id": ws})
	leader := dbfx.Agent(t, name+"-leader", runtime, testutil.Cols{"workspace_id": ws})
	return dbfx.Squad(t, name, leader, testutil.Cols{"workspace_id": ws})
}

func postFloor(t *testing.T, ws, name string) *testutil.Response {
	t.Helper()
	return testutil.Call(t, testHandler.CreateCompanyFloor,
		floorReq("", ws, http.MethodPost, "/api/company/floors", map[string]any{"name": name}, nil))
}

func putSeatsResponse(t *testing.T, ws string, items any) *testutil.Response {
	t.Helper()
	return testutil.Call(t, testHandler.PutCompanySeats,
		floorReq("", ws, http.MethodPut, "/api/company/seats", items, nil))
}

// Under the floors limit a floor is created; at the limit it is a 402 with the
// exact numbers, and no floor row is written.
func TestPlanLimitFloorsUnderAndAtTheLimit(t *testing.T) {
	requireCompanyDB(t)
	ws := planLimitWorkspace(t)
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateFloors: 2})

	postFloor(t, ws, "Floor A").Want(http.StatusCreated)
	postFloor(t, ws, "Floor B").Want(http.StatusCreated)
	wantPlanLimit(t, postFloor(t, ws, "Floor C"), "floors", 2, 2)
	if n := companyWorkspaceFloors(t, ws); n != 2 {
		t.Fatalf("floors = %d, want 2: a refused floor must not leave a row", n)
	}
}

// A squad seated in a room takes one; at the limit a seat is a 402, and moving a
// squad that already holds a room takes none.
func TestPlanLimitRoomsSeatAndMove(t *testing.T) {
	requireCompanyDB(t)
	ws := planLimitWorkspace(t)
	floorID := createFloorIn(t, ws, "Rooms floor")
	a := planLimitSquad(t, ws, "room-a")
	b := planLimitSquad(t, ws, "room-b")
	c := planLimitSquad(t, ws, "room-c")
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateRooms: 2})

	putSeatsResponse(t, ws, []companySeatRequest{{SquadID: a, FloorID: &floorID, Slot: planLimitInt(0)}}).Want(http.StatusOK)
	putSeatsResponse(t, ws, []companySeatRequest{{SquadID: b, FloorID: &floorID, Slot: planLimitInt(1)}}).Want(http.StatusOK)
	wantPlanLimit(t, putSeatsResponse(t, ws, []companySeatRequest{{SquadID: c, FloorID: &floorID, Slot: planLimitInt(2)}}), "rooms", 2, 2)
	if n := companyWorkspaceSeatedRooms(t, ws); n != 2 {
		t.Fatalf("seated rooms = %d, want 2: a refused seat must not leave one", n)
	}

	// A squad that already holds a room moves without taking another.
	putSeatsResponse(t, ws, []companySeatRequest{{SquadID: a, FloorID: &floorID, Slot: planLimitInt(4)}}).Want(http.StatusOK)
	if n := companyWorkspaceSeatedRooms(t, ws); n != 2 {
		t.Fatalf("seated rooms after a move = %d, want 2", n)
	}
}

// Creating a squad past the rooms limit is a 402 and writes no squad: a squad
// holds one room, so the squad count is the room count.
func TestPlanLimitRoomsAutoSeatRefusesTheSquad(t *testing.T) {
	requireCompanyDB(t)
	ws := planLimitWorkspace(t)
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateRooms: 1, entitlement.GateFloors: 5})

	first := createSquadIn(t, ws, "Auto first")
	if first.FloorID == nil || first.CompanySlot == nil {
		t.Fatalf("the first squad takes the one room, got %v/%v", first.FloorID, first.CompanySlot)
	}
	leader := dbfx.Agent(t, "Auto second-leader", dbfx.Runtime(t, "Auto second-runtime", testutil.Cols{"workspace_id": ws}), testutil.Cols{"workspace_id": ws})
	wantPlanLimit(t, testutil.Call(t, testHandler.CreateSquad, floorReq("", ws, http.MethodPost, "/api/squads",
		map[string]any{"name": "Auto second", "leader_id": leader}, nil)), "rooms", 1, 1)
	if n := dbfx.Count(t, `SELECT count(*) FROM squad WHERE workspace_id = $1 AND archived_at IS NULL`, ws); n != 1 {
		t.Fatalf("squads = %d, want 1: a refused squad must not be written", n)
	}
	if n := companyWorkspaceFloors(t, ws); n != 1 {
		t.Fatalf("floors = %d, want 1: a refused squad makes no floor", n)
	}
}

// A squad that needs a new floor past the floors limit is refused with the
// floors gate; the squad count stays at what the floors hold.
func TestPlanLimitFloorsAutoSeatRefusesAtTheFloorLimit(t *testing.T) {
	requireCompanyDB(t)
	ws := planLimitWorkspace(t)
	setPlanLimitGates(t, ws, map[entitlement.GateName]int{entitlement.GateFloors: 1, entitlement.GateRooms: 20})

	for i := 0; i < companySlotsPerFloor; i++ {
		createSquadIn(t, ws, "Fill "+string(rune('a'+i)))
	}
	leader := dbfx.Agent(t, "Overflow-leader", dbfx.Runtime(t, "Overflow-runtime", testutil.Cols{"workspace_id": ws}), testutil.Cols{"workspace_id": ws})
	wantPlanLimit(t, testutil.Call(t, testHandler.CreateSquad, floorReq("", ws, http.MethodPost, "/api/squads",
		map[string]any{"name": "Overflow", "leader_id": leader}, nil)), "floors", 1, 1)
	if n := dbfx.Count(t, `SELECT count(*) FROM squad WHERE workspace_id = $1 AND archived_at IS NULL`, ws); n != companySlotsPerFloor {
		t.Fatalf("squads = %d, want %d: a refused squad must not be written", n, companySlotsPerFloor)
	}
	if n := companyWorkspaceFloors(t, ws); n != 1 {
		t.Fatalf("floors = %d, want 1", n)
	}
}
