package fleet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Lifecycle tests use an in-memory store, a scripted driver and a fake clock;
// none of them needs a database or Docker.

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func newClock() *fakeClock { return &fakeClock{now: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sleeps = append(c.sleeps, d)
	c.now = c.now.Add(d)
	return nil
}

func (c *fakeClock) slept() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sleeps)
}

type memToken struct {
	plain   string
	expires time.Time
	revoked bool
}

type memStore struct {
	mu      sync.Mutex
	clock   *fakeClock
	nodes   map[string]*Node // by node id
	tokens  map[string][]*memToken
	seq     int
	noOwner bool
}

func newMemStore(c *fakeClock) *memStore {
	return &memStore{clock: c, nodes: map[string]*Node{}, tokens: map[string][]*memToken{}}
}

func (s *memStore) CreateNode(_ context.Context, ws, owner, instance, name string) (Node, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.nodes {
		if n.WorkspaceID == ws {
			return *n, false, nil
		}
	}
	s.seq++
	n := &Node{ID: fmt.Sprintf("node-id-%d", s.seq), WorkspaceID: ws, OwnerID: owner, InstanceID: instance, Name: name,
		Status: StatusPending, LastActiveAt: s.clock.now, CreatedAt: s.clock.now}
	s.nodes[n.ID] = n
	return *n, true, nil
}

func (s *memStore) NodeByWorkspace(_ context.Context, ws string) (Node, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.nodes {
		if n.WorkspaceID == ws {
			return *n, true, nil
		}
	}
	return Node{}, false, nil
}

func (s *memStore) NodeByID(_ context.Context, id string) (Node, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.nodes[id]; ok {
		return *n, true, nil
	}
	return Node{}, false, nil
}

func (s *memStore) ListAllNodes(context.Context) ([]Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Node
	for _, n := range s.nodes {
		out = append(out, *n)
	}
	slices.SortFunc(out, func(a, b Node) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (s *memStore) SetStatus(_ context.Context, id, status string) (Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.nodes[id]
	if !ok {
		return Node{}, errors.New("no such node")
	}
	n.Status = status
	return *n, nil
}

func (s *memStore) TouchNode(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes[id].LastActiveAt = at
	return nil
}

func (s *memStore) DeleteNode(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.nodes, id)
	delete(s.tokens, id)
	return nil
}

func (s *memStore) IssueToken(_ context.Context, id string, exp time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plain, _, err := NewToken()
	if err != nil {
		return "", err
	}
	s.tokens[id] = append(s.tokens[id], &memToken{plain: plain, expires: exp})
	return plain, nil
}

func (s *memStore) RevokeTokens(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tokens[id] {
		t.revoked = true
	}
	return nil
}

func (s *memStore) TokenExpiry(_ context.Context, id string) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best time.Time
	found := false
	for _, t := range s.tokens[id] {
		if !t.revoked && (!found || t.expires.After(best)) {
			best, found = t.expires, true
		}
	}
	return best, found, nil
}

func (s *memStore) CountActiveNodes(context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, v := range s.nodes {
		switch v.Status {
		case StatusPending, StatusLaunching, StatusRunning, StatusStopping:
			n++
		}
	}
	return n, nil
}

func (s *memStore) WorkspaceOwner(context.Context, string) (string, bool, error) {
	if s.noOwner {
		return "", false, nil
	}
	return "owner-1", true, nil
}

func (s *memStore) status(ws string) string {
	n, _, _ := s.NodeByWorkspace(context.Background(), ws)
	return n.Status
}

func (s *memStore) liveTokens(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, t := range s.tokens[id] {
		if !t.revoked {
			n++
		}
	}
	return n
}

// seed adds a node in the given status with one live token that expires at exp.
func (s *memStore) seed(ws, status string, lastActive, exp time.Time) Node {
	n, _, _ := s.CreateNode(context.Background(), ws, "owner-1", "node-"+ws, "")
	s.mu.Lock()
	s.nodes[n.ID].Status = status
	s.nodes[n.ID].LastActiveAt = lastActive
	s.mu.Unlock()
	_, _ = s.IssueToken(context.Background(), n.ID, exp)
	n, _, _ = s.NodeByWorkspace(context.Background(), ws)
	return n
}

type scriptDriver struct {
	mu          sync.Mutex
	calls       []string
	statuses    []string // returned by Status in order; the last one repeats
	createFails int      // Create fails this many times first
	startFails  int
	gate        chan struct{} // when set, Create waits for it to close
	tokens      []string
}

func (d *scriptDriver) record(s string) {
	d.mu.Lock()
	d.calls = append(d.calls, s)
	d.mu.Unlock()
}

func (d *scriptDriver) count(prefix string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (d *scriptDriver) Create(_ context.Context, _ NodeSpec) error {
	d.record("create")
	if d.gate != nil {
		<-d.gate
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.createFails > 0 {
		d.createFails--
		return errors.New("create failed")
	}
	return nil
}

func (d *scriptDriver) SetToken(_ context.Context, _, token string) error {
	d.record("settoken")
	d.mu.Lock()
	d.tokens = append(d.tokens, token)
	d.mu.Unlock()
	return nil
}

func (d *scriptDriver) Start(context.Context, string) error {
	d.record("start")
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.startFails > 0 {
		d.startFails--
		return errors.New("start failed")
	}
	return nil
}

func (d *scriptDriver) Stop(context.Context, string) error { d.record("stop"); return nil }

func (d *scriptDriver) Remove(_ context.Context, _ string, keep bool) error {
	d.record(fmt.Sprintf("remove keep=%v", keep))
	return nil
}

func (d *scriptDriver) Status(context.Context, string) (string, error) {
	d.record("status")
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.statuses) == 0 {
		return StatusRunning, nil
	}
	s := d.statuses[0]
	if len(d.statuses) > 1 {
		d.statuses = d.statuses[1:]
	}
	return s, nil
}

type fakeQueue struct {
	available bool
	work      map[string]Work
}

func (q *fakeQueue) Available() bool { return q.available }
func (q *fakeQueue) Work(_ context.Context, ids []string) (map[string]Work, error) {
	out := map[string]Work{}
	for _, id := range ids {
		if w, ok := q.work[id]; ok {
			out[id] = w
		}
	}
	return out, nil
}

type fakeEntitlement struct {
	mu  sync.Mutex
	not map[string]bool
}

func (e *fakeEntitlement) Entitled(ws string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.not[ws]
}

type recReporter struct {
	mu   sync.Mutex
	list []Report
}

func (r *recReporter) Report(_ context.Context, rep Report) {
	r.mu.Lock()
	r.list = append(r.list, rep)
	r.mu.Unlock()
}

func (r *recReporter) kinds() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, x := range r.list {
		out = append(out, x.Kind)
	}
	return out
}

type rig struct {
	svc   *Service
	store *memStore
	drv   *scriptDriver
	clock *fakeClock
	queue *fakeQueue
	ent   *fakeEntitlement
	rep   *recReporter
}

func newRig(maxNodes int) *rig {
	c := newClock()
	r := &rig{
		store: newMemStore(c), drv: &scriptDriver{}, clock: c,
		queue: &fakeQueue{available: true, work: map[string]Work{}},
		ent:   &fakeEntitlement{not: map[string]bool{}}, rep: &recReporter{},
	}
	r.svc = NewService(ServiceDeps{
		Store: r.store, Driver: r.drv, Queue: r.queue, Entitlement: r.ent, Reporter: r.rep, Clock: c,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		APIURL: "https://api.example.test", GatewayURL: "https://gateway.example.test",
		TokenTTL: 720 * time.Hour, MaxNodes: maxNodes,
	})
	return r
}

func TestConcurrentEnsureCreatesOneNode(t *testing.T) {
	r := newRig(5)
	r.drv.gate = make(chan struct{})
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := r.svc.Ensure(context.Background(), "ws-a")
			if err != nil {
				t.Errorf("Ensure: %v", err)
			}
			ids <- n.ID
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(r.drv.gate)
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	if len(seen) != 1 {
		t.Fatalf("Ensure returned %d different nodes, want 1", len(seen))
	}
	if n := r.drv.count("create"); n != 1 {
		t.Fatalf("driver Create calls = %d, want 1", n)
	}
}

func TestIdleThirtyMinutesStops(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	r.store.seed("ws-a", StatusRunning, now.Add(-29*time.Minute), now.Add(700*time.Hour))
	r.svc.Sweep(context.Background())
	if n := r.drv.count("stop"); n != 0 {
		t.Fatalf("stopped after 29 minutes idle (%d Stop calls)", n)
	}
	r.clock.Sleep(context.Background(), 90*time.Second)
	r.svc.Sweep(context.Background())
	if n := r.drv.count("stop"); n != 1 {
		t.Fatalf("Stop calls after 30 minutes idle = %d, want 1", n)
	}
	if got := r.store.status("ws-a"); got != StatusStopped {
		t.Fatalf("status = %s, want stopped", got)
	}
	if n := r.drv.count("remove"); n != 0 {
		t.Fatalf("an idle stop removed the machine")
	}
}

func TestQueuedOrRunningWorkKeepsNodeAlive(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	r.store.seed("ws-a", StatusRunning, now.Add(-2*time.Hour), now.Add(700*time.Hour))
	r.queue.work["ws-a"] = Work{Running: 1}
	r.svc.Sweep(context.Background())
	if n := r.drv.count("stop"); n != 0 {
		t.Fatalf("stopped a node with a task in progress")
	}
}

func TestNewWorkStartsLastAfterTheNodeSettles(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   string
		statuses []string
	}{
		{"stopped", StatusStopped, []string{StatusStopped}},
		{"stopping", StatusStopping, []string{StatusStopping, StatusStopping, StatusStopped}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(5)
			now := r.clock.Now()
			n := r.store.seed("ws-a", tc.status, now.Add(-time.Hour), now.Add(700*time.Hour))
			r.drv.statuses = tc.statuses
			r.queue.work["ws-a"] = Work{Queued: 1}
			r.svc.Sweep(context.Background())

			r.drv.mu.Lock()
			calls := slices.Clone(r.drv.calls)
			r.drv.mu.Unlock()
			if len(calls) == 0 || calls[len(calls)-1] != "start" {
				t.Fatalf("calls = %v, want Start last", calls)
			}
			if r.drv.count("start") != 1 {
				t.Fatalf("calls = %v, want exactly one Start", calls)
			}
			if i := slices.Index(calls, "start"); slices.Contains(calls[:i], "stop") {
				t.Fatalf("calls = %v: Stop after the node had settled", calls)
			}
			if got := r.store.status("ws-a"); got != StatusLaunching {
				t.Fatalf("status = %s, want launching", got)
			}
			// Start signs in with a fresh token; the one the node had is revoked.
			if len(r.drv.tokens) != 1 || r.store.liveTokens(n.ID) != 1 {
				t.Fatalf("tokens written = %d, live tokens = %d, want 1 and 1", len(r.drv.tokens), r.store.liveTokens(n.ID))
			}
			exp, _, _ := r.store.TokenExpiry(context.Background(), n.ID)
			if !exp.Equal(r.clock.Now().Add(720*time.Hour)) && exp.Before(r.clock.Now().Add(719*time.Hour)) {
				t.Fatalf("new token expires at %v, want about 720h from now", exp)
			}
		})
	}
}

func TestEnsureStartsAStoppedNode(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	r.store.seed("ws-a", StatusStopped, now.Add(-time.Hour), now.Add(700*time.Hour))
	n, err := r.svc.Ensure(context.Background(), "ws-a")
	if err != nil || n.Status != StatusLaunching || r.drv.count("start") != 1 || r.drv.count("create") != 0 {
		t.Fatalf("Ensure = %+v, %v; starts=%d creates=%d", n, err, r.drv.count("start"), r.drv.count("create"))
	}
}

func TestFailedCreateRetriesThreeTimesThenFails(t *testing.T) {
	r := newRig(5)
	r.drv.createFails = 10
	n, err := r.svc.Ensure(context.Background(), "ws-a")
	if !errors.Is(err, ErrProvisionFailed) {
		t.Fatalf("err = %v, want ErrProvisionFailed", err)
	}
	if got := r.drv.count("create"); got != 3 {
		t.Fatalf("Create attempts = %d, want 3", got)
	}
	sl := r.clock.slept()
	if len(sl) != 2 || sl[0] <= 0 || sl[1] <= sl[0] {
		t.Fatalf("back-off sleeps = %v, want two growing delays", sl)
	}
	if n.Status != StatusFailed || r.store.status("ws-a") != StatusFailed {
		t.Fatalf("status = %s / %s, want failed", n.Status, r.store.status("ws-a"))
	}
	if r.store.liveTokens(n.ID) != 0 {
		t.Fatal("a failed node kept a live token")
	}
	if k := r.rep.kinds(); !slices.Equal(k, []string{ReportCreateFailed}) {
		t.Fatalf("reports = %v, want [create_failed]", k)
	}
}

func TestCreateThatSucceedsOnTheThirdAttempt(t *testing.T) {
	r := newRig(5)
	r.drv.createFails = 2
	n, err := r.svc.Ensure(context.Background(), "ws-a")
	if err != nil || n.Status != StatusLaunching || r.drv.count("create") != 3 {
		t.Fatalf("Ensure = %+v, %v after %d attempts", n, err, r.drv.count("create"))
	}
	if len(r.rep.kinds()) != 0 {
		t.Fatalf("reports = %v, want none", r.rep.kinds())
	}
}

func TestFailedStartRetriesThreeTimesThenFails(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	n := r.store.seed("ws-a", StatusStopped, now, now.Add(700*time.Hour))
	r.drv.startFails = 10
	_, err := r.svc.Ensure(context.Background(), "ws-a")
	if !errors.Is(err, ErrProvisionFailed) || r.drv.count("start") != 3 {
		t.Fatalf("err = %v, Start attempts = %d, want ErrProvisionFailed and 3", err, r.drv.count("start"))
	}
	if r.store.status("ws-a") != StatusFailed || r.store.liveTokens(n.ID) != 0 {
		t.Fatalf("status = %s, live tokens = %d", r.store.status("ws-a"), r.store.liveTokens(n.ID))
	}
	if k := r.rep.kinds(); !slices.Equal(k, []string{ReportStartFailed}) {
		t.Fatalf("reports = %v, want [start_failed]", k)
	}
}

func TestExpiredEntitlementStopsAndKeepsData(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	n := r.store.seed("ws-a", StatusRunning, now, now.Add(700*time.Hour))
	r.queue.work["ws-a"] = Work{Running: 1}
	r.ent.not["ws-a"] = true
	r.svc.Sweep(context.Background())
	if r.drv.count("stop") != 1 || r.drv.count("remove") != 0 {
		t.Fatalf("calls = %v, want one Stop and no Remove", r.drv.calls)
	}
	if r.store.status("ws-a") != StatusStopped {
		t.Fatalf("status = %s, want stopped", r.store.status("ws-a"))
	}
	if _, ok, _ := r.store.NodeByWorkspace(context.Background(), "ws-a"); !ok || n.ID == "" {
		t.Fatal("the node record was removed")
	}
	// Queued work does not start a node whose workspace is not entitled.
	r.queue.work["ws-a"] = Work{Queued: 1}
	r.svc.Sweep(context.Background())
	if r.drv.count("start") != 0 {
		t.Fatal("started a node of a workspace that is not entitled")
	}
	if _, err := r.svc.Ensure(context.Background(), "ws-a"); !errors.Is(err, ErrNotEntitled) {
		t.Fatalf("Ensure err = %v, want ErrNotEntitled", err)
	}
	if _, err := r.svc.Ensure(context.Background(), "ws-other"); err != nil {
		t.Fatalf("Ensure for an entitled workspace: %v", err)
	}
	r.ent.not["ws-new"] = true
	if _, err := r.svc.Ensure(context.Background(), "ws-new"); !errors.Is(err, ErrNotEntitled) || r.drv.count("create") != 1 {
		t.Fatalf("Ensure for a workspace without entitlement created a node: %v", err)
	}
}

func TestWorkspaceDeletionRemovesDataAndRevokesTokens(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	n := r.store.seed("ws-a", StatusRunning, now, now.Add(700*time.Hour))
	tokens := r.store.tokens[n.ID]
	if err := r.svc.RemoveForWorkspace(context.Background(), "ws-a"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.drv.calls, []string{"remove keep=false"}) {
		t.Fatalf("calls = %v, want [remove keep=false]", r.drv.calls)
	}
	for _, tk := range tokens {
		if !tk.revoked {
			t.Fatal("a token of the removed node is still live")
		}
	}
	if _, ok, _ := r.store.NodeByWorkspace(context.Background(), "ws-a"); ok {
		t.Fatal("the node record is still there")
	}
	if err := r.svc.RemoveForWorkspace(context.Background(), "ws-none"); err != nil {
		t.Fatalf("removing a workspace without a node: %v", err)
	}
}

func TestOverTheCapCreatesNothingAndReports(t *testing.T) {
	for _, max := range []int{0, 1} {
		r := newRig(max)
		if max == 1 {
			now := r.clock.Now()
			r.store.seed("ws-busy", StatusRunning, now, now.Add(700*time.Hour))
		}
		_, err := r.svc.Ensure(context.Background(), "ws-a")
		if !errors.Is(err, ErrCapReached) {
			t.Fatalf("max %d: err = %v, want ErrCapReached", max, err)
		}
		if r.drv.count("create") != 0 {
			t.Fatalf("max %d: created a node over the cap", max)
		}
		if _, ok, _ := r.store.NodeByWorkspace(context.Background(), "ws-a"); ok {
			t.Fatalf("max %d: left a node record behind", max)
		}
		if k := r.rep.kinds(); !slices.Equal(k, []string{ReportCapReached}) {
			t.Fatalf("max %d: reports = %v, want [cap_reached]", max, k)
		}
		// Asking again does not report again within the hour.
		_, _ = r.svc.Ensure(context.Background(), "ws-a")
		if len(r.rep.kinds()) != 1 {
			t.Fatalf("max %d: repeated report: %v", max, r.rep.kinds())
		}
	}
}

func TestTokenNearExpiryStopsOnlyWithoutATaskInProgress(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	n := r.store.seed("ws-a", StatusRunning, now, now.Add(23*time.Hour))
	r.queue.work["ws-a"] = Work{Running: 1}
	r.svc.Sweep(context.Background())
	if r.drv.count("stop") != 0 {
		t.Fatal("rotated the token under a task in progress")
	}
	r.queue.work["ws-a"] = Work{}
	r.svc.Sweep(context.Background())
	if r.drv.count("stop") != 1 || r.store.status("ws-a") != StatusStopped {
		t.Fatalf("calls = %v, status = %s, want a Stop and stopped", r.drv.calls, r.store.status("ws-a"))
	}
	// The next start signs in with a new token.
	r.queue.work["ws-a"] = Work{Queued: 1}
	r.svc.Sweep(context.Background())
	exp, ok, _ := r.store.TokenExpiry(context.Background(), n.ID)
	if r.drv.count("start") != 1 || !ok || exp.Before(now.Add(24*time.Hour)) {
		t.Fatalf("start calls = %d, token expiry = %v, want a restart on a token valid beyond 24h", r.drv.count("start"), exp)
	}
}

func TestTokenFarFromExpiryIsLeftAlone(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	r.store.seed("ws-a", StatusRunning, now, now.Add(25*time.Hour))
	r.svc.Sweep(context.Background())
	if r.drv.count("stop") != 0 {
		t.Fatal("stopped a node whose token is valid for 25 more hours")
	}
}

func TestBlindQueueMakesNoIdleDecisionAndReports(t *testing.T) {
	r := newRig(5)
	r.queue.available = false
	now := r.clock.Now()
	r.store.seed("ws-a", StatusRunning, now.Add(-5*time.Hour), now.Add(time.Hour))
	r.svc.Sweep(context.Background())
	r.svc.Sweep(context.Background())
	if r.drv.count("stop") != 0 {
		t.Fatal("stopped a node while the queue could not be read")
	}
	if k := r.rep.kinds(); !slices.Equal(k, []string{ReportQueueUnavailable}) {
		t.Fatalf("reports = %v, want one queue_unavailable", k)
	}
}

func TestSweepMarksALaunchingNodeRunningAndAStoppedContainerStopped(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	r.store.seed("ws-a", StatusLaunching, now, now.Add(700*time.Hour))
	r.drv.statuses = []string{StatusRunning}
	r.svc.Sweep(context.Background())
	if r.store.status("ws-a") != StatusRunning {
		t.Fatalf("status = %s, want running", r.store.status("ws-a"))
	}
	r.drv.statuses = []string{StatusStopped}
	r.svc.Sweep(context.Background())
	if r.store.status("ws-a") != StatusStopped {
		t.Fatalf("status = %s, want stopped", r.store.status("ws-a"))
	}
}

func TestRunSweepsPeriodically(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	r.store.seed("ws-a", StatusRunning, now.Add(-time.Hour), now.Add(700*time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { r.svc.Run(ctx, 5*time.Millisecond); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for r.drv.count("stop") == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if r.drv.count("stop") == 0 {
		t.Fatal("Run never swept")
	}
}
