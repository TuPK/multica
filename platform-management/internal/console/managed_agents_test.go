package console

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/managedagent"
)

// Managed agent routes (platform API Phase 1). Fake UUIDs and test values only.

const (
	managedAgentID = "ababab00-0000-4000-8000-000000000001"
	managedRunID   = "cdcdcd00-0000-4000-8000-000000000001"
)

// fakeManagedAgents serves canned rows and records the calls it gets.
type fakeManagedAgents struct {
	rows     []managedagent.Agent
	err      error
	lastList string
	creates  []managedagent.CreateInput
	updates  []managedagent.UpdateInput
	status   []string // "pause <id>" or "resume <id>"
	actors   []managedagent.Actor
	bill     fakeBilling // Phase 2 calls and their canned results
}

func fakeManagedRow(status string) managedagent.Agent {
	return managedagent.Agent{
		AgentID: managedAgentID, WorkspaceID: wsID, WorkspaceName: wsName, RuntimeID: managedRunID,
		BillingMode: "free", Status: status, FreeTaskCap: 2, CreatedAt: t0,
	}
}

func (f *fakeManagedAgents) List(_ context.Context, workspaceID string) ([]managedagent.Agent, error) {
	f.lastList = workspaceID
	return f.rows, f.err
}

func (f *fakeManagedAgents) Create(_ context.Context, by managedagent.Actor, in managedagent.CreateInput) (managedagent.Agent, error) {
	f.creates = append(f.creates, in)
	f.actors = append(f.actors, by)
	if f.err != nil {
		return managedagent.Agent{}, f.err
	}
	return fakeManagedRow(managedagent.StatusActive), nil
}

func (f *fakeManagedAgents) Update(_ context.Context, by managedagent.Actor, agentID string, in managedagent.UpdateInput) (managedagent.Agent, error) {
	f.updates = append(f.updates, in)
	f.actors = append(f.actors, by)
	if f.err != nil {
		return managedagent.Agent{}, f.err
	}
	return fakeManagedRow(managedagent.StatusActive), nil
}

func (f *fakeManagedAgents) Pause(_ context.Context, by managedagent.Actor, agentID string) (managedagent.Agent, error) {
	f.status = append(f.status, "pause "+agentID)
	f.actors = append(f.actors, by)
	if f.err != nil {
		return managedagent.Agent{}, f.err
	}
	return fakeManagedRow(managedagent.StatusPaused), nil
}

func (f *fakeManagedAgents) Resume(_ context.Context, by managedagent.Actor, agentID string) (managedagent.Agent, error) {
	f.status = append(f.status, "resume "+agentID)
	f.actors = append(f.actors, by)
	if f.err != nil {
		return managedagent.Agent{}, f.err
	}
	return fakeManagedRow(managedagent.StatusActive), nil
}

const managedPath = "/api/platform/managed-agents"

func validCreateBody() string {
	return `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"  Test Robot  ","model":"model-x","free_task_cap":2}`
}

// writes reports whether the fake got any write call.
func (f *fakeManagedAgents) writes() int {
	return len(f.creates) + len(f.updates) + len(f.status)
}

func TestManagedAgentListShapeHasTheContractFieldsOnly(t *testing.T) {
	e := newEnv(t)
	e.managed.rows = []managedagent.Agent{fakeManagedRow(managedagent.StatusActive)}
	rec := e.do(adminID, "GET", managedPath, "")
	wantStatus(t, rec, http.StatusOK)

	var body struct {
		Rows []map[string]any `json:"managed_agents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Rows) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	var keys []string
	for k := range body.Rows[0] {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"agent_id", "billing_mode", "created_at", "free_task_cap", "metered_from", "runtime_id", "status", "workspace_id", "workspace_name"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	row := body.Rows[0]
	if row["free_task_cap"] != float64(2) || row["metered_from"] != nil || row["workspace_name"] != wsName || row["status"] != "active" {
		t.Errorf("row = %v", row)
	}
}

func TestManagedAgentListEmptyIsAnArray(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "GET", managedPath, "")
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"managed_agents":[]`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestManagedAgentListFilterByWorkspace(t *testing.T) {
	e := newEnv(t)
	wantStatus(t, e.do(adminID, "GET", managedPath+"?workspace_id="+strings.ToUpper(wsID), ""), http.StatusOK)
	if e.managed.lastList != wsID {
		t.Errorf("filter = %q, want %q (canonical)", e.managed.lastList, wsID)
	}
	wantCode(t, e.do(adminID, "GET", managedPath+"?workspace_id=nope", ""), http.StatusBadRequest, "invalid_request")
}

func TestManagedAgentReadIsSystemAdminAndSupportOnly(t *testing.T) {
	for _, u := range []string{tadminID, billID} {
		e := newEnv(t)
		wantUnknownRoute(t, e.do(u, "GET", managedPath, ""))
		wantUnknownRoute(t, e.do(u, "POST", managedPath, validCreateBody()))
		if e.managed.writes() != 0 || e.managed.lastList != "" {
			t.Fatalf("a refused request reached the service: %+v", e.managed)
		}
	}
	e := newEnv(t)
	wantStatus(t, e.do(suppID, "GET", managedPath, ""), http.StatusOK)
}

// Support lists managed agents and gets 403 forbidden on every write, not the flat 404.
func TestManagedAgentSupportGets403OnWrites(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(suppID, "POST", managedPath, validCreateBody()), http.StatusForbidden, "forbidden")
	wantCode(t, e.do(suppID, "PATCH", managedPath+"/"+managedAgentID, `{"free_task_cap":3}`), http.StatusForbidden, "forbidden")
	wantCode(t, e.do(suppID, "POST", managedPath+"/"+managedAgentID+"/pause", ""), http.StatusForbidden, "forbidden")
	wantCode(t, e.do(suppID, "POST", managedPath+"/"+managedAgentID+"/resume", ""), http.StatusForbidden, "forbidden")
	if e.managed.writes() != 0 {
		t.Fatalf("a support write reached the service: %+v", e.managed)
	}
}

func TestManagedAgentSystemAdminWrites(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", managedPath, validCreateBody())
	wantStatus(t, rec, http.StatusCreated)
	if got := decode(t, rec)["managed_agent"].(map[string]any)["agent_id"]; got != managedAgentID {
		t.Errorf("created agent_id = %v", got)
	}
	wantStatus(t, e.do(adminID, "PATCH", managedPath+"/"+managedAgentID, `{"free_task_cap":3}`), http.StatusOK)
	wantStatus(t, e.do(adminID, "POST", managedPath+"/"+managedAgentID+"/pause", ""), http.StatusOK)
	rec = e.do(adminID, "POST", managedPath+"/"+managedAgentID+"/resume", "")
	wantStatus(t, rec, http.StatusOK)
	if got := decode(t, rec)["managed_agent"].(map[string]any)["status"]; got != "active" {
		t.Errorf("resume status = %v", got)
	}
	if len(e.managed.status) != 2 || e.managed.status[0] != "pause "+managedAgentID || e.managed.status[1] != "resume "+managedAgentID {
		t.Errorf("status calls = %v", e.managed.status)
	}
	for _, a := range e.managed.actors {
		if a.ID != adminID || a.Label != adminMail {
			t.Errorf("actor = %+v, want the system_admin", a)
		}
	}
}

func TestManagedAgentCreatePassesTheTrimmedInput(t *testing.T) {
	e := newEnv(t)
	body := `{"workspace_id":"` + strings.ToUpper(wsID) + `","runtime_id":"` + managedRunID + `","name":"  Test Robot  ","model":" model-x ","free_task_cap":0,"description":"  test note  "}`
	wantStatus(t, e.do(adminID, "POST", managedPath, body), http.StatusCreated)
	if len(e.managed.creates) != 1 {
		t.Fatalf("creates = %d", len(e.managed.creates))
	}
	got := e.managed.creates[0]
	if got.WorkspaceID != wsID || got.RuntimeID != managedRunID || got.Name != "Test Robot" || got.Model != "model-x" ||
		got.FreeTaskCap != 0 || got.Description != "test note" {
		t.Errorf("input = %+v", got)
	}
}

func TestManagedAgentCreateRejectsInvalidBodies(t *testing.T) {
	bodies := map[string]string{
		"empty body":           ``,
		"not json":             `not json`,
		"two values":           validCreateBody() + ` {}`,
		"unknown field":        `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":1,"extra":1}`,
		"missing workspace":    `{"runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":1}`,
		"workspace not a uuid": `{"workspace_id":"nope","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":1}`,
		"runtime not a uuid":   `{"workspace_id":"` + wsID + `","runtime_id":"nope","name":"a","model":"m","free_task_cap":1}`,
		"blank name":           `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"   ","model":"m","free_task_cap":1}`,
		"missing model":        `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","free_task_cap":1}`,
		"missing cap":          `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m"}`,
		"negative cap":         `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":-1}`,
		"fractional cap":       `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":1.5}`,
		"string cap":           `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":"5"}`,
		"cap over int32":       `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":2147483648}`,
		"nul in description":   `{"workspace_id":"` + wsID + `","runtime_id":"` + managedRunID + `","name":"a","model":"m","free_task_cap":1,"description":"x\u0000y"}`,
	}
	for name, body := range bodies {
		e := newEnv(t)
		rec := e.do(adminID, "POST", managedPath, body)
		if rec.Code != http.StatusBadRequest || decode(t, rec)["code"] != "invalid_request" {
			t.Errorf("%s: %d %s, want 400 invalid_request", name, rec.Code, rec.Body.String())
		}
		if e.managed.writes() != 0 {
			t.Errorf("%s reached the service", name)
		}
	}
}

func TestManagedAgentUpdateRejectsInvalidBodies(t *testing.T) {
	bodies := map[string]string{
		"no fields":         `{}`,
		"only null fields":  `{"free_task_cap":null}`,
		"negative cap":      `{"free_task_cap":-1}`,
		"blank name":        `{"name":"  "}`,
		"unknown field":     `{"name":"a","bogus":1}`,
		"cap is a string":   `{"free_task_cap":"3"}`,
		"not json":          `[1,2]`,
		"model is a number": `{"model":7}`,
	}
	for name, body := range bodies {
		e := newEnv(t)
		rec := e.do(adminID, "PATCH", managedPath+"/"+managedAgentID, body)
		if rec.Code != http.StatusBadRequest || decode(t, rec)["code"] != "invalid_request" {
			t.Errorf("%s: %d %s, want 400 invalid_request", name, rec.Code, rec.Body.String())
		}
		if e.managed.writes() != 0 {
			t.Errorf("%s reached the service", name)
		}
	}
}

func TestManagedAgentUpdatePassesOnlyTheSentFields(t *testing.T) {
	e := newEnv(t)
	wantStatus(t, e.do(adminID, "PATCH", managedPath+"/"+managedAgentID, `{"free_task_cap":3}`), http.StatusOK)
	wantStatus(t, e.do(adminID, "PATCH", managedPath+"/"+managedAgentID, `{"name":" New Name ","model":"m2"}`), http.StatusOK)
	if len(e.managed.updates) != 2 {
		t.Fatalf("updates = %d", len(e.managed.updates))
	}
	capOnly := e.managed.updates[0]
	if capOnly.FreeTaskCap == nil || *capOnly.FreeTaskCap != 3 || capOnly.Name != nil || capOnly.Model != nil {
		t.Errorf("cap update = %+v", capOnly)
	}
	name := e.managed.updates[1]
	if name.FreeTaskCap != nil || name.Name == nil || *name.Name != "New Name" || name.Model == nil || *name.Model != "m2" {
		t.Errorf("name update = %+v", name)
	}
}

func TestManagedAgentInvalidAgentIDIsNotFound(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(adminID, "PATCH", managedPath+"/not-a-uuid", `{"free_task_cap":1}`), http.StatusNotFound, "not_found")
	wantCode(t, e.do(adminID, "POST", managedPath+"/not-a-uuid/pause", ""), http.StatusNotFound, "not_found")
	if e.managed.writes() != 0 {
		t.Fatal("a malformed id reached the service")
	}
}

// Each refusal of the service keeps its status and code. An unexpected error is a
// 500 whose text is not shown.
func TestManagedAgentServiceRefusalsKeepTheirCode(t *testing.T) {
	cases := []struct {
		err    *managedagent.Error
		status int
		code   string
	}{
		{&managedagent.Error{Status: 503, Code: managedagent.CodeUnconfigured, Message: "not configured"}, 503, "managed_agent_api_unconfigured"},
		{&managedagent.Error{Status: 400, Code: managedagent.CodeInvalidRuntime, Message: "not in workspace"}, 400, "invalid_runtime"},
		{&managedagent.Error{Status: 409, Code: managedagent.CodeRuntimeOffline, Message: "offline"}, 409, "runtime_offline"},
		{&managedagent.Error{Status: 404, Code: managedagent.CodeNotFound, Message: "no such row"}, 404, "managed_agent_not_found"},
		{&managedagent.Error{Status: 403, Code: managedagent.CodeForbidden, Message: "not allowed"}, 403, "forbidden"},
		{&managedagent.Error{Status: 502, Code: managedagent.CodeAPIError, Message: "refused"}, 502, "delegora_api_error"},
	}
	for _, c := range cases {
		e := newEnv(t)
		e.managed.err = c.err
		wantCode(t, e.do(adminID, "POST", managedPath, validCreateBody()), c.status, c.code)
	}

	e := newEnv(t)
	e.managed.err = errors.New("database password is hunter2")
	rec := e.do(adminID, "POST", managedPath, validCreateBody())
	wantCode(t, rec, http.StatusInternalServerError, "internal")
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("a 500 shows the error text: %s", rec.Body.String())
	}
}

func TestManagedAgentWritesNeedTheConsoleOrigin(t *testing.T) {
	e := newEnv(t)
	rec := e.doWith(adminID, "POST", managedPath, validCreateBody(), "")
	if rec.Code == http.StatusCreated {
		t.Fatalf("a write with no Origin was accepted: %s", rec.Body.String())
	}
	if e.managed.writes() != 0 {
		t.Fatal("a write with no Origin reached the service")
	}
}
