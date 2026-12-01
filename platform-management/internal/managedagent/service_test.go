package managedagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
)

// Test values only: fake UUIDs, a fake operator token and a fake model name.
const (
	svcWorkspace = "bbbbbbbb-0000-4000-8000-000000000001"
	svcRuntime   = "cdcdcd00-0000-4000-8000-000000000001"
	svcAgent     = "ababab00-0000-4000-8000-000000000001"
	svcNew       = "ababab00-0000-4000-8000-000000000002"
	svcModel     = "test-model-secret-7"
	svcToken     = "mul_test0000000000000000000000000000000000"
)

var svcActor = Actor{ID: "aaaaaaaa-0000-4000-8000-000000000001", Label: "staff@example.test"}

// fakeStore keeps rows by agent id and records every write that reaches it.
type fakeStore struct {
	rows     map[string]Agent
	audits   []audit.Entry
	locks    []string
	caps     []int32
	statuses []string
	txs      int
}

func newFakeStore(rows ...Agent) *fakeStore {
	s := &fakeStore{rows: map[string]Agent{}}
	for _, r := range rows {
		s.rows[r.AgentID] = r
	}
	return s
}

func (s *fakeStore) List(_ context.Context, workspaceID string) ([]Agent, error) {
	var out []Agent
	for _, r := range s.rows {
		if workspaceID == "" || r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *fakeStore) Get(_ context.Context, agentID string) (Agent, error) {
	r, ok := s.rows[agentID]
	if !ok {
		return Agent{}, ErrNotFound
	}
	return r, nil
}

func (s *fakeStore) InTx(_ context.Context, fn func(Tx) error) error {
	s.txs++
	return fn(&fakeTx{s: s})
}

type fakeTx struct{ s *fakeStore }

func (t *fakeTx) InsertAuditEvent(_ context.Context, e audit.Entry) error {
	t.s.audits = append(t.s.audits, e)
	return nil
}

func (t *fakeTx) Lock(_ context.Context, agentID string) (Agent, error) {
	t.s.locks = append(t.s.locks, agentID)
	r, ok := t.s.rows[agentID]
	if !ok {
		return Agent{}, ErrNotFound
	}
	return r, nil
}

func (t *fakeTx) SetFreeTaskCap(_ context.Context, agentID string, cap int32) error {
	r, ok := t.s.rows[agentID]
	if !ok {
		return ErrNotFound
	}
	r.FreeTaskCap = cap
	t.s.rows[agentID] = r
	t.s.caps = append(t.s.caps, cap)
	return nil
}

func (t *fakeTx) SetStatus(_ context.Context, agentID, status string) error {
	r, ok := t.s.rows[agentID]
	if !ok {
		return ErrNotFound
	}
	r.Status = status
	t.s.rows[agentID] = r
	t.s.statuses = append(t.s.statuses, status)
	return nil
}

// fakeServer records the calls the Delegora server would get.
type fakeServer struct {
	createdID string
	createErr error
	updateErr error
	creates   []CreateInput
	updates   []fakeUpdate
}

type fakeUpdate struct {
	workspaceID, agentID string
	in                   ServerUpdate
}

func (f *fakeServer) CreateAgent(_ context.Context, in CreateInput) (string, error) {
	f.creates = append(f.creates, in)
	if f.createErr != nil {
		return "", f.createErr
	}
	return f.createdID, nil
}

func (f *fakeServer) UpdateAgent(_ context.Context, workspaceID, agentID string, in ServerUpdate) error {
	f.updates = append(f.updates, fakeUpdate{workspaceID, agentID, in})
	return f.updateErr
}

func svcRow(status string, cap int32) Agent {
	return Agent{
		AgentID: svcAgent, WorkspaceID: svcWorkspace, WorkspaceName: "Test Workspace", RuntimeID: svcRuntime,
		BillingMode: "free", Status: status, FreeTaskCap: cap, CreatedAt: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func newSvc(store *fakeStore, server Server) *Service {
	return New(Deps{Store: store, Server: server, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func wantRefusal(t *testing.T, err error, status int, code string) {
	t.Helper()
	var me *Error
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want *Error %s", err, code)
	}
	if me.Status != status || me.Code != code {
		t.Fatalf("err = %d %s, want %d %s", me.Status, me.Code, status, code)
	}
}

func int32p(v int32) *int32 { return &v }
func strp(s string) *string { return &s }

// Create asks the server, which writes the managed row. The platform writes no
// managed row and records one audit row.
func TestCreateWritesNoManagedRowAndOneAudit(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{createdID: svcAgent}
	svc := newSvc(store, srv)

	row, err := svc.Create(context.Background(), svcActor, CreateInput{
		WorkspaceID: svcWorkspace, RuntimeID: svcRuntime, Name: "Test", Model: svcModel, FreeTaskCap: 2,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(srv.creates) != 1 || srv.creates[0].WorkspaceID != svcWorkspace || srv.creates[0].FreeTaskCap != 2 {
		t.Errorf("server creates = %+v", srv.creates)
	}
	if len(store.locks) != 0 || len(store.caps) != 0 || len(store.statuses) != 0 {
		t.Errorf("create wrote the managed row: locks %v caps %v statuses %v", store.locks, store.caps, store.statuses)
	}
	if len(store.audits) != 1 || store.audits[0].Action != audit.ActionManagedAgentCreated {
		t.Fatalf("audits = %+v, want one %s", store.audits, audit.ActionManagedAgentCreated)
	}
	if row.AgentID != svcAgent || row.FreeTaskCap != 2 {
		t.Errorf("row = %+v", row)
	}
}

func TestCreateWithoutServerIsUnconfigured(t *testing.T) {
	store := newFakeStore()
	_, err := newSvc(store, nil).Create(context.Background(), svcActor, CreateInput{WorkspaceID: svcWorkspace, RuntimeID: svcRuntime, Name: "n", Model: "m"})
	wantRefusal(t, err, 503, CodeUnconfigured)
	if store.txs != 0 {
		t.Errorf("unconfigured create opened %d transactions", store.txs)
	}
}

func TestCreateRefusedByServerWritesNothing(t *testing.T) {
	store := newFakeStore()
	srv := &fakeServer{createErr: &Error{Status: 409, Code: CodeRuntimeOffline, Message: "the runtime is offline"}}
	_, err := newSvc(store, srv).Create(context.Background(), svcActor, CreateInput{WorkspaceID: svcWorkspace, RuntimeID: svcRuntime, Name: "n", Model: "m"})
	wantRefusal(t, err, 409, CodeRuntimeOffline)
	if len(store.audits) != 0 || store.txs != 0 {
		t.Errorf("a refused create wrote: audits %d txs %d", len(store.audits), store.txs)
	}
}

func TestCreateWithoutAManagedRowIs502(t *testing.T) {
	store := newFakeStore()
	srv := &fakeServer{createdID: svcNew}
	_, err := newSvc(store, srv).Create(context.Background(), svcActor, CreateInput{WorkspaceID: svcWorkspace, RuntimeID: svcRuntime, Name: "n", Model: "m"})
	wantRefusal(t, err, 502, CodeAPIError)
	if len(store.audits) != 0 {
		t.Errorf("audits = %d, want none", len(store.audits))
	}
}

// A cap change never reaches the server, and it works without the server API.
func TestCapChangeNeverCallsTheServer(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{}
	row, err := newSvc(store, srv).Update(context.Background(), svcActor, svcAgent, UpdateInput{FreeTaskCap: int32p(5)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(srv.updates) != 0 || len(srv.creates) != 0 {
		t.Errorf("server calls: updates %v creates %v", srv.updates, srv.creates)
	}
	if len(store.caps) != 1 || store.caps[0] != 5 || row.FreeTaskCap != 5 {
		t.Errorf("caps = %v, row cap = %d", store.caps, row.FreeTaskCap)
	}
	if len(store.audits) != 1 || store.audits[0].Action != audit.ActionManagedAgentFreeTaskCap {
		t.Fatalf("audits = %+v", store.audits)
	}
	if d := store.audits[0].Detail; d["from"] != int32(2) || d["to"] != int32(5) {
		t.Errorf("cap detail = %v, want from 2 to 5", d)
	}
}

func TestCapChangeWorksWithoutServerAPI(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	row, err := newSvc(store, nil).Update(context.Background(), svcActor, svcAgent, UpdateInput{FreeTaskCap: int32p(0)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if row.FreeTaskCap != 0 {
		t.Errorf("cap = %d, want 0", row.FreeTaskCap)
	}
}

// A name or model change goes to the server and writes only the audit row.
func TestNameChangeGoesToTheServerAndAuditsFieldNamesOnly(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{}
	_, err := newSvc(store, srv).Update(context.Background(), svcActor, svcAgent, UpdateInput{Name: strp("Renamed"), Model: strp(svcModel)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(srv.updates) != 1 || srv.updates[0].workspaceID != svcWorkspace || srv.updates[0].agentID != svcAgent {
		t.Fatalf("server updates = %+v", srv.updates)
	}
	if got := srv.updates[0].in; got.Name == nil || *got.Name != "Renamed" || got.Model == nil || *got.Model != svcModel {
		t.Errorf("server input = %+v", got)
	}
	if len(store.caps) != 0 || len(store.statuses) != 0 {
		t.Errorf("a name change wrote the managed row: caps %v statuses %v", store.caps, store.statuses)
	}
	if len(store.audits) != 1 || store.audits[0].Action != audit.ActionManagedAgentUpdated {
		t.Fatalf("audits = %+v", store.audits)
	}
	raw, _ := json.Marshal(store.audits[0].Detail)
	if !strings.Contains(string(raw), `"fields"`) || strings.Contains(string(raw), svcModel) || strings.Contains(string(raw), "Renamed") {
		t.Errorf("audit detail = %s, want field names only", raw)
	}
}

func TestNameChangeWithoutServerAPIIsUnconfigured(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	_, err := newSvc(store, nil).Update(context.Background(), svcActor, svcAgent, UpdateInput{Model: strp(svcModel)})
	wantRefusal(t, err, 503, CodeUnconfigured)
	if len(store.audits) != 0 || len(store.caps) != 0 {
		t.Errorf("an unconfigured change wrote: audits %d caps %v", len(store.audits), store.caps)
	}
}

// When the server refuses a name change, the cap in the same request is not
// changed either.
func TestRefusedNameChangeChangesNothing(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{updateErr: &Error{Status: 403, Code: CodeForbidden, Message: "not allowed"}}
	_, err := newSvc(store, srv).Update(context.Background(), svcActor, svcAgent, UpdateInput{Name: strp("x"), FreeTaskCap: int32p(9)})
	wantRefusal(t, err, 403, CodeForbidden)
	if len(store.caps) != 0 || len(store.audits) != 0 || store.rows[svcAgent].FreeTaskCap != 2 {
		t.Errorf("a refused change wrote: caps %v audits %d", store.caps, len(store.audits))
	}
}

// A request with a name and a cap calls the server once and writes two audit rows.
func TestCombinedChangeAuditsEachKind(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{}
	row, err := newSvc(store, srv).Update(context.Background(), svcActor, svcAgent, UpdateInput{Name: strp("x"), FreeTaskCap: int32p(4)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(srv.updates) != 1 || row.FreeTaskCap != 4 {
		t.Errorf("server calls %d, cap %d", len(srv.updates), row.FreeTaskCap)
	}
	actions := []string{}
	for _, a := range store.audits {
		actions = append(actions, a.Action)
	}
	if strings.Join(actions, ",") != audit.ActionManagedAgentUpdated+","+audit.ActionManagedAgentFreeTaskCap {
		t.Errorf("audit actions = %v", actions)
	}
}

// Pause and resume change only the managed row, and each records one audit row.
func TestPauseAndResumeWriteOnlyTheManagedRow(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{}
	svc := newSvc(store, srv)

	row, err := svc.Pause(context.Background(), svcActor, svcAgent)
	if err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if row.Status != StatusPaused {
		t.Errorf("status after pause = %q", row.Status)
	}
	row, err = svc.Resume(context.Background(), svcActor, svcAgent)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if row.Status != StatusActive {
		t.Errorf("status after resume = %q", row.Status)
	}
	if len(srv.updates) != 0 || len(srv.creates) != 0 {
		t.Errorf("pause or resume called the server")
	}
	if len(store.caps) != 0 || len(store.statuses) != 2 || store.statuses[0] != StatusPaused || store.statuses[1] != StatusActive {
		t.Errorf("statuses = %v caps = %v", store.statuses, store.caps)
	}
	if len(store.audits) != 2 || store.audits[0].Action != audit.ActionManagedAgentPaused || store.audits[1].Action != audit.ActionManagedAgentResumed {
		t.Fatalf("audits = %+v", store.audits)
	}
	if d := store.audits[0].Detail; d["from"] != StatusActive || d["to"] != StatusPaused {
		t.Errorf("pause detail = %v", d)
	}
}

func TestPauseWorksWithoutServerAPI(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	row, err := newSvc(store, nil).Pause(context.Background(), svcActor, svcAgent)
	if err != nil || row.Status != StatusPaused {
		t.Fatalf("Pause = %+v, %v", row, err)
	}
}

func TestMissingAgentIsNotFoundAndWritesNothing(t *testing.T) {
	store := newFakeStore()
	svc := newSvc(store, &fakeServer{})
	_, err := svc.Pause(context.Background(), svcActor, svcNew)
	wantRefusal(t, err, 404, CodeNotFound)
	_, err = svc.Update(context.Background(), svcActor, svcNew, UpdateInput{FreeTaskCap: int32p(1)})
	wantRefusal(t, err, 404, CodeNotFound)
	_, err = svc.Update(context.Background(), svcActor, svcNew, UpdateInput{Name: strp("x")})
	wantRefusal(t, err, 404, CodeNotFound)
	if len(store.audits) != 0 {
		t.Errorf("audits = %d for a missing agent", len(store.audits))
	}
}

// Every audit row names the staff actor and the workspace of the agent, and holds
// no token, model or custom argument.
func TestAuditRowsNameTheActorAndHoldNoSecrets(t *testing.T) {
	store := newFakeStore(svcRow(StatusActive, 2))
	srv := &fakeServer{}
	svc := newSvc(store, srv)
	if _, err := svc.Update(context.Background(), svcActor, svcAgent, UpdateInput{Model: strp(svcModel), FreeTaskCap: int32p(3)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Pause(context.Background(), svcActor, svcAgent); err != nil {
		t.Fatal(err)
	}
	if len(store.audits) != 3 {
		t.Fatalf("audits = %d, want 3", len(store.audits))
	}
	for _, a := range store.audits {
		if a.ActorType != audit.ActorStaff || a.ActorID != svcActor.ID || a.ActorLabel != svcActor.Label {
			t.Errorf("%s actor = %s %s %s", a.Action, a.ActorType, a.ActorID, a.ActorLabel)
		}
		// The workspace stays empty so owners cannot see the write.
		if a.WorkspaceID != "" || a.TargetType != "managed_agent" || a.TargetID != svcAgent {
			t.Errorf("%s target = %s %s workspace %q, want empty workspace", a.Action, a.TargetType, a.TargetID, a.WorkspaceID)
		}
		raw, _ := json.Marshal(a.Detail)
		for _, leaked := range []string{svcModel, svcToken, "custom"} {
			if strings.Contains(string(raw), leaked) {
				t.Errorf("%s detail leaks %q: %s", a.Action, leaked, raw)
			}
		}
	}
}

func TestNewDefaultsTheLogger(t *testing.T) {
	if New(Deps{Store: newFakeStore()}).log == nil {
		t.Fatal("no logger")
	}
}
