package console

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/fleet"
	"github.com/TuPK/multica/platform-management/internal/fleetadmin"
	"github.com/TuPK/multica/platform-management/internal/modelgateway"
)

// The fleet routes run the real fleetadmin.Admin and fleet.Service over an in-memory
// node store, a fake machine driver, a fake cap store and a recording audit writer.

const (
	nodeRunID  = "f0000000-0000-0000-0000-000000000001"
	nodeStopID = "f0000000-0000-0000-0000-000000000002"
	nodeWS1    = "bbbbbbbb-0000-0000-0000-0000000000a1"
	nodeWS2    = "bbbbbbbb-0000-0000-0000-0000000000a2"
)

// fakeNodeStore is the part of fleet.NodeStore that the operator actions use. Any other
// method panics through the nil embedded interface, so a stray call shows up.
type fakeNodeStore struct {
	fleet.NodeStore
	mu      sync.Mutex
	nodes   map[string]*fleet.Node
	revoked map[string]bool
}

func (s *fakeNodeStore) ListAllNodes(context.Context) ([]fleet.Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []fleet.Node
	for _, n := range s.nodes {
		out = append(out, *n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *fakeNodeStore) NodeByID(_ context.Context, id string) (fleet.Node, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.nodes[id]; ok {
		return *n, true, nil
	}
	return fleet.Node{}, false, nil
}

func (s *fakeNodeStore) SetStatus(_ context.Context, id, status string) (fleet.Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.nodes[id]
	if !ok {
		return fleet.Node{}, errors.New("no such node")
	}
	n.Status = status
	return *n, nil
}

func (s *fakeNodeStore) RevokeTokens(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked[id] = true
	return nil
}

func (s *fakeNodeStore) DeleteNode(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.nodes, id)
	return nil
}

type fakeFleetDriver struct {
	mu       sync.Mutex
	stops    []string
	removes  []string
	keepData []bool
	err      error
}

func (d *fakeFleetDriver) Create(context.Context, fleet.NodeSpec) error   { return nil }
func (d *fakeFleetDriver) SetToken(context.Context, string, string) error { return nil }
func (d *fakeFleetDriver) Start(context.Context, string) error            { return nil }
func (d *fakeFleetDriver) Status(context.Context, string) (string, error) { return "", nil }
func (d *fakeFleetDriver) Stop(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.stops = append(d.stops, id)
	return nil
}
func (d *fakeFleetDriver) Remove(_ context.Context, id string, keep bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.removes = append(d.removes, id)
	d.keepData = append(d.keepData, keep)
	return nil
}

type recordingAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (a *recordingAudit) InsertAuditEvent(_ context.Context, e audit.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

func (a *recordingAudit) list() []audit.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]audit.Entry(nil), a.entries...)
}

// fakeCaps keeps the cap rows in memory. Set builds the entry and records it only when
// the write works, as the real store does inside one transaction.
type fakeCaps struct {
	mu   sync.Mutex
	rows []modelgateway.CapRow
	fail error
	log  *recordingAudit
}

func (c *fakeCaps) List(context.Context) ([]modelgateway.CapRow, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]modelgateway.CapRow(nil), c.rows...), nil
}

func (c *fakeCaps) Set(ctx context.Context, in modelgateway.SetCap, entry func(old *int64) audit.Entry) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail != nil {
		return c.fail
	}
	ws := in.WorkspaceID
	if ws == "" {
		ws = modelgateway.NilWorkspaceID
	}
	var old *int64
	for i := range c.rows {
		if c.rows[i].Kind == in.Kind && c.rows[i].WorkspaceID == ws {
			v := c.rows[i].CapMicroUSD
			old = &v
			c.rows[i].CapMicroUSD = in.CapMicroUSD
			return audit.Record(ctx, c.log, entry(old))
		}
	}
	c.rows = append(c.rows, modelgateway.CapRow{Kind: in.Kind, WorkspaceID: ws, CapMicroUSD: in.CapMicroUSD, UpdatedAt: t0})
	return audit.Record(ctx, c.log, entry(nil))
}

type fakeUsage struct{ months map[string]int64 }

func (u fakeUsage) WorkspaceMonthsMicroUSD(context.Context, time.Time) (map[string]int64, error) {
	return u.months, nil
}
func (u fakeUsage) GlobalDayMicroUSD(context.Context, time.Time) (int64, error) { return 0, nil }

type fleetFixture struct {
	admin *fleetadmin.Admin
	store *fakeNodeStore
	drv   *fakeFleetDriver
	caps  *fakeCaps
	log   *recordingAudit
}

func newFleetFixture() *fleetFixture {
	f := &fleetFixture{log: &recordingAudit{}, drv: &fakeFleetDriver{}}
	f.store = &fakeNodeStore{revoked: map[string]bool{}, nodes: map[string]*fleet.Node{
		nodeRunID: {ID: nodeRunID, WorkspaceID: nodeWS1, OwnerID: custID, InstanceID: "node-run", Name: "run",
			Status: fleet.StatusRunning, LastActiveAt: t0.Add(-5 * time.Minute), CreatedAt: t0.Add(-48 * time.Hour)},
		nodeStopID: {ID: nodeStopID, WorkspaceID: nodeWS2, OwnerID: custID, InstanceID: "node-stop", Name: "stop",
			Status: fleet.StatusStopped, LastActiveAt: t0.Add(-3 * time.Hour), CreatedAt: t0.Add(-72 * time.Hour)},
	}}
	f.caps = &fakeCaps{log: f.log}
	svc := fleet.NewService(fleet.ServiceDeps{Store: f.store, Driver: f.drv, Queue: fleet.NoQueue{}})
	f.admin = fleetadmin.New(fleetadmin.Deps{
		Nodes: svc, Lister: f.store, Usage: fakeUsage{months: map[string]int64{nodeWS1: 1_250_000}},
		Caps: f.caps, Audit: f.log, Now: func() time.Time { return t0 },
	})
	return f
}

func objects(t *testing.T, v any) []map[string]any {
	t.Helper()
	list, ok := v.([]any)
	if !ok {
		t.Fatalf("not a list: %v", v)
	}
	var out []map[string]any
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestFleetNodeListShowsStatusAndLastActiveAndNoTokenMaterial(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "GET", "/api/platform/fleet/nodes", "")
	wantStatus(t, rec, 200)
	nodes := objects(t, decode(t, rec)["nodes"])
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2: %s", len(nodes), rec.Body.String())
	}
	byID := map[string]map[string]any{}
	for _, n := range nodes {
		byID[n["id"].(string)] = n
	}
	run := byID[nodeRunID]
	if run["status"] != "running" || run["workspace_id"] != nodeWS1 || run["last_active_at"] != ts(t0.Add(-5*time.Minute)) {
		t.Errorf("running node = %v", run)
	}
	if run["month_cost_micro_usd"] != float64(1_250_000) {
		t.Errorf("month cost = %v, want 1250000", run["month_cost_micro_usd"])
	}
	if byID[nodeStopID]["status"] != "stopped" || byID[nodeStopID]["month_cost_micro_usd"] != float64(0) {
		t.Errorf("stopped node = %v", byID[nodeStopID])
	}
	// The node carries no token, hash, instance name or owner: these are the only keys.
	allowed := map[string]bool{"id": true, "workspace_id": true, "name": true, "status": true,
		"last_active_at": true, "created_at": true, "month_cost_micro_usd": true}
	for _, n := range nodes {
		for k := range n {
			if !allowed[k] {
				t.Errorf("node has the key %q", k)
			}
		}
	}
	if body := strings.ToLower(rec.Body.String()); strings.Contains(body, "token") || strings.Contains(body, "hash") || strings.Contains(body, "mcn_") {
		t.Errorf("the list shows token material: %s", rec.Body.String())
	}
}

func TestFleetListIsForSystemAdminOnly(t *testing.T) {
	e := newEnv(t)
	for _, u := range []string{suppID, billID, tadminID, custID, ""} {
		wantUnknownRoute(t, e.do(u, "GET", "/api/platform/fleet/nodes", ""))
		wantUnknownRoute(t, e.do(u, "GET", "/api/platform/fleet/model-caps", ""))
	}
}

func TestStopAndRemoveAreForSystemAdminOnly(t *testing.T) {
	for _, action := range []string{"stop", "remove"} {
		for _, user := range []string{suppID, billID, tadminID} {
			e := newEnv(t)
			rec := e.do(user, "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/"+action, "")
			wantCode(t, rec, 403, "forbidden")
			if len(e.fleet.drv.stops)+len(e.fleet.drv.removes) != 0 {
				t.Errorf("%s as %s reached the machine host", action, e.dir.emails[user])
			}
			if len(e.fleet.log.list()) != 0 || e.fleet.store.revoked[nodeRunID] {
				t.Errorf("%s as %s changed something", action, e.dir.emails[user])
			}
		}
		e := newEnv(t)
		wantUnknownRoute(t, e.do(custID, "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/"+action, ""))
		wantUnknownRoute(t, e.do("", "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/"+action, ""))
	}
}

func TestSystemAdminStopsAMachineAndItIsAudited(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/stop", "")
	wantStatus(t, rec, 200)
	if got := decode(t, rec)["node"].(map[string]any)["status"]; got != "stopped" {
		t.Fatalf("status = %v, want stopped", got)
	}
	if len(e.fleet.drv.stops) != 1 || e.fleet.drv.stops[0] != "node-run" || len(e.fleet.drv.removes) != 0 {
		t.Fatalf("driver stops %v removes %v", e.fleet.drv.stops, e.fleet.drv.removes)
	}
	entries := e.fleet.log.list()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %+v, want 1", entries)
	}
	a := entries[0]
	wantStaffActor(t, a, adminID, adminMail)
	if a.Action != audit.ActionFleetNodeStopped || a.TargetType != "fleet_node" || a.TargetID != nodeRunID {
		t.Fatalf("entry = %+v", a)
	}
	if a.Detail["workspace_id"] != nodeWS1 {
		t.Fatalf("detail = %v, want the workspace id", a.Detail)
	}
}

func TestSystemAdminRemovesAMachineKeepingItsData(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/remove", "")
	wantStatus(t, rec, 200)
	if len(e.fleet.drv.removes) != 1 || len(e.fleet.drv.keepData) != 1 || !e.fleet.drv.keepData[0] {
		t.Fatalf("driver removes %v keepData %v, want one call that keeps the data", e.fleet.drv.removes, e.fleet.drv.keepData)
	}
	if !e.fleet.store.revoked[nodeRunID] {
		t.Fatal("the machine's tokens were not revoked")
	}
	if _, ok := e.fleet.store.nodes[nodeRunID]; ok {
		t.Fatal("the node record is still there")
	}
	entries := e.fleet.log.list()
	if len(entries) != 1 || entries[0].Action != audit.ActionFleetNodeRemoved || entries[0].TargetID != nodeRunID {
		t.Fatalf("audit entries = %+v", entries)
	}
	wantStaffActor(t, entries[0], adminID, adminMail)
}

func TestAFailedStopOrRemoveWritesNoAuditEntry(t *testing.T) {
	for _, action := range []string{"stop", "remove"} {
		e := newEnv(t)
		e.fleet.drv.err = errors.New("host said: leak-marker")
		rec := e.do(adminID, "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/"+action, "")
		wantCode(t, rec, 502, "host_unavailable")
		if strings.Contains(rec.Body.String(), "leak-marker") {
			t.Errorf("%s: the host error reached the client: %s", action, rec.Body.String())
		}
		if n := len(e.fleet.log.list()); n != 0 {
			t.Errorf("%s: a failed call wrote %d audit entries", action, n)
		}
	}
}

func TestStopAndRemoveAnswerAnUnknownOrWrongStateMachine(t *testing.T) {
	e := newEnv(t)
	for _, action := range []string{"stop", "remove"} {
		wantCode(t, e.do(adminID, "POST", "/api/platform/fleet/nodes/f0000000-0000-0000-0000-0000000000ff/"+action, ""), 404, "not_found")
		wantCode(t, e.do(adminID, "POST", "/api/platform/fleet/nodes/not-a-uuid/"+action, ""), 404, "not_found")
	}
	// A machine that is already stopped cannot be stopped again.
	wantCode(t, e.do(adminID, "POST", "/api/platform/fleet/nodes/"+nodeStopID+"/stop", ""), 409, "node_state")
	if len(e.fleet.log.list()) != 0 || len(e.fleet.drv.stops) != 0 {
		t.Fatal("a refused call changed something")
	}
}

func TestFleetWritesNeedTheConsoleOrigin(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.doWith(adminID, "POST", "/api/platform/fleet/nodes/"+nodeRunID+"/stop", "", "https://evil.example.com"), 403, "bad_origin")
	wantCode(t, e.doWith(adminID, "PUT", "/api/platform/fleet/model-caps", `{"kind":"global_daily","cap_micro_usd":1}`, ""), 403, "bad_origin")
	if len(e.fleet.drv.stops) != 0 || len(e.fleet.caps.rows) != 0 {
		t.Fatal("a cross-origin write got through")
	}
}

const globalCapBody = `{"kind":"global_daily","cap_micro_usd":20000000}`

func TestSettingACapWritesAnAuditEntry(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "PUT", "/api/platform/fleet/model-caps", globalCapBody)
	wantStatus(t, rec, 200)
	entries := e.fleet.log.list()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %+v, want 1", entries)
	}
	a := entries[0]
	wantStaffActor(t, a, adminID, adminMail)
	if a.Action != audit.ActionModelCapChanged || a.TargetType != "model_cap" || a.TargetID != "global_daily" {
		t.Fatalf("entry = %+v", a)
	}
	if a.Detail["new_cap_micro_usd"] != int64(20_000_000) || a.Detail["old_cap_micro_usd"] != nil {
		t.Fatalf("detail = %v, want the new cap and no old one", a.Detail)
	}

	// A second change records the value it replaced.
	wantStatus(t, e.do(adminID, "PUT", "/api/platform/fleet/model-caps", `{"kind":"global_daily","cap_micro_usd":30000000}`), 200)
	entries = e.fleet.log.list()
	if len(entries) != 2 || entries[1].Detail["old_cap_micro_usd"] != int64(20_000_000) || entries[1].Detail["new_cap_micro_usd"] != int64(30_000_000) {
		t.Fatalf("second entry = %+v", entries)
	}

	rec = e.do(adminID, "GET", "/api/platform/fleet/model-caps", "")
	wantStatus(t, rec, 200)
	caps := objects(t, decode(t, rec)["caps"])
	if len(caps) != 1 || caps[0]["kind"] != "global_daily" || caps[0]["cap_micro_usd"] != float64(30_000_000) || caps[0]["workspace_id"] != nil {
		t.Fatalf("caps = %v", caps)
	}
}

func TestSettingAWorkspaceOverrideNamesTheWorkspaceInTheAudit(t *testing.T) {
	e := newEnv(t)
	body := `{"kind":"workspace_monthly","workspace_id":"` + nodeWS1 + `","cap_micro_usd":5000000}`
	wantStatus(t, e.do(adminID, "PUT", "/api/platform/fleet/model-caps", body), 200)
	entries := e.fleet.log.list()
	if len(entries) != 1 || entries[0].Detail["workspace_id"] != nodeWS1 || entries[0].TargetID != "workspace_monthly" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestAFailedCapWriteWritesNoAuditEntry(t *testing.T) {
	e := newEnv(t)
	e.fleet.caps.fail = errors.New("db down: leak-marker")
	rec := e.do(adminID, "PUT", "/api/platform/fleet/model-caps", globalCapBody)
	wantCode(t, rec, 500, "internal")
	if strings.Contains(rec.Body.String(), "leak-marker") {
		t.Fatalf("the error text reached the client: %s", rec.Body.String())
	}
	if n := len(e.fleet.log.list()); n != 0 {
		t.Fatalf("a failed write left %d audit entries", n)
	}
}

func TestSettingACapIsForSystemAdminOnly(t *testing.T) {
	for _, user := range []string{suppID, billID, tadminID} {
		e := newEnv(t)
		wantCode(t, e.do(user, "PUT", "/api/platform/fleet/model-caps", globalCapBody), 403, "forbidden")
		if len(e.fleet.caps.rows) != 0 || len(e.fleet.log.list()) != 0 {
			t.Errorf("a cap change by %s wrote something", e.dir.emails[user])
		}
	}
	e := newEnv(t)
	wantUnknownRoute(t, e.do(custID, "PUT", "/api/platform/fleet/model-caps", globalCapBody))
}

func TestSettingACapChecksTheBody(t *testing.T) {
	for name, body := range map[string]string{
		"no kind":             `{"cap_micro_usd":1}`,
		"unknown kind":        `{"kind":"weekly","cap_micro_usd":1}`,
		"zero cap":            `{"kind":"global_daily","cap_micro_usd":0}`,
		"negative cap":        `{"kind":"global_daily","cap_micro_usd":-5}`,
		"no cap":              `{"kind":"global_daily"}`,
		"cap too large":       `{"kind":"global_daily","cap_micro_usd":9000000000000000000}`,
		"override no space":   `{"kind":"workspace_monthly","cap_micro_usd":1}`,
		"override bad space":  `{"kind":"workspace_monthly","workspace_id":"x","cap_micro_usd":1}`,
		"global with space":   `{"kind":"global_daily","workspace_id":"` + nodeWS1 + `","cap_micro_usd":1}`,
		"default with space":  `{"kind":"workspace_monthly_default","workspace_id":"` + nodeWS1 + `","cap_micro_usd":1}`,
		"unknown field":       `{"kind":"global_daily","cap_micro_usd":1,"extra":true}`,
		"cap as text":         `{"kind":"global_daily","cap_micro_usd":"1"}`,
		"cap with a fraction": `{"kind":"global_daily","cap_micro_usd":1.5}`,
		"not json":            `nope`,
	} {
		e := newEnv(t)
		rec := e.do(adminID, "PUT", "/api/platform/fleet/model-caps", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400; %s", name, rec.Code, rec.Body.String())
		}
		if len(e.fleet.caps.rows) != 0 || len(e.fleet.log.list()) != 0 {
			t.Errorf("%s: a refused body wrote something", name)
		}
	}
}

func TestFleetRoutesAnswer503WhenFleetIsNotConfigured(t *testing.T) {
	e := newEnvWithoutFleet(t)
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/platform/fleet/nodes", ""},
		{"GET", "/api/platform/fleet/model-caps", ""},
		{"POST", "/api/platform/fleet/nodes/" + nodeRunID + "/stop", ""},
		{"POST", "/api/platform/fleet/nodes/" + nodeRunID + "/remove", ""},
		{"PUT", "/api/platform/fleet/model-caps", globalCapBody},
	} {
		wantCode(t, e.do(adminID, c.method, c.path, c.body), 503, "fleet_unavailable")
	}
}
