package fleet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// NodeStore is what the lifecycle needs from the fleet tables. *Store is the
// production implementation.
type NodeStore interface {
	CreateNode(ctx context.Context, workspaceID, ownerID, instanceID, name string) (Node, bool, error)
	NodeByWorkspace(ctx context.Context, workspaceID string) (Node, bool, error)
	NodeByID(ctx context.Context, nodeID string) (Node, bool, error)
	ListAllNodes(ctx context.Context) ([]Node, error)
	SetStatus(ctx context.Context, nodeID, status string) (Node, error)
	TouchNode(ctx context.Context, nodeID string, at time.Time) error
	DeleteNode(ctx context.Context, nodeID string) error
	IssueToken(ctx context.Context, nodeID string, expiresAt time.Time) (string, error)
	RevokeTokens(ctx context.Context, nodeID string) error
	TokenExpiry(ctx context.Context, nodeID string) (time.Time, bool, error)
	CountActiveNodes(ctx context.Context) (int, error)
	WorkspaceOwner(ctx context.Context, workspaceID string) (string, bool, error)
}

var _ NodeStore = (*Store)(nil)

// Work is what the task queue holds for one workspace.
type Work struct {
	Queued, Running int
	// LastActivity is the latest time a task of the workspace was created,
	// dispatched, started or completed. Zero when there is none.
	LastActivity time.Time
}

// QueueReader reads the task queue. It never writes it.
type QueueReader interface {
	// Available reports whether the queue can be read at all. A reader that is
	// not configured returns no work, which must not be taken for an idle queue.
	Available() bool
	Work(ctx context.Context, workspaceIDs []string) (map[string]Work, error)
}

// Entitlement says whether a workspace may have a managed machine.
type Entitlement interface{ Entitled(workspaceID string) bool }

// Clock is the time source of the lifecycle.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// Report kinds.
const (
	ReportCreateFailed     = "create_failed"
	ReportStartFailed      = "start_failed"
	ReportCapReached       = "cap_reached"
	ReportQueueUnavailable = "queue_unavailable"
	ReportRemoveFailed     = "remove_failed"
)

// Provisioning refusals, counted by the Observer next to the Report kinds.
const (
	ReasonNotEntitled = "not_entitled"
	ReasonNoOwner     = "no_owner"
)

// Report is something an operator should look at.
type Report struct{ Kind, WorkspaceID, NodeID, Detail string }

// Reporter tells the operator.
type Reporter interface {
	Report(ctx context.Context, r Report)
}

// Errors of Ensure.
var (
	ErrNotEntitled     = errors.New("fleet: the workspace has no managed machine")
	ErrCapReached      = errors.New("fleet: the maximum number of machines is reached")
	ErrProvisionFailed = errors.New("fleet: the machine could not be started")
	ErrTerminating     = errors.New("fleet: the machine is being removed")
	ErrNoOwner         = errors.New("fleet: the workspace has no owner")
	errNotSettled      = errors.New("fleet: the machine did not stop in time")
)

// ServiceDeps are the dependencies and settings of a Service.
type ServiceDeps struct {
	Store       NodeStore
	Driver      Driver
	Queue       QueueReader
	Entitlement Entitlement
	Reporter    Reporter
	// Observer receives provisioning durations and errors. Nil counts nothing.
	Observer Observer
	Clock    Clock
	Log      *slog.Logger

	// APIURL and GatewayURL are the addresses a machine is given.
	APIURL, GatewayURL string
	// TokenTTL is how long a node token is valid.
	TokenTTL time.Duration
	// MaxNodes caps the machines that hold a container. 0 allows none.
	MaxNodes int
	// IdleAfter, RotateWithin and BackoffBase default to 30m, 24h and 5s.
	IdleAfter, RotateWithin, BackoffBase time.Duration
}

const (
	// maxAttempts is how many times a create or start is tried.
	maxAttempts = 3
	// settleTries and settleEvery bound the wait for a stopping machine.
	settleTries = 30
	settleEvery = 2 * time.Second
	// reportEvery is how often the same standing condition is reported again.
	reportEvery = time.Hour
)

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// LogReporter reports to the log, at error level.
type LogReporter struct{ Log *slog.Logger }

// Report implements Reporter.
func (l LogReporter) Report(_ context.Context, r Report) {
	l.Log.Error("fleet: operator report", "kind", r.Kind, "workspace_id", r.WorkspaceID, "node_id", r.NodeID, "detail", r.Detail)
}

// Service runs the lifecycle of the workspaces' machines.
type Service struct {
	ServiceDeps

	capMu    sync.Mutex // makes "count active nodes, then reserve one" atomic
	locksMu  sync.Mutex
	locks    map[string]*sync.Mutex
	reportMu sync.Mutex
	reported map[string]time.Time
}

// NewService returns a Service. Unset settings take their defaults.
func NewService(d ServiceDeps) *Service {
	if d.Clock == nil {
		d.Clock = realClock{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Reporter == nil {
		d.Reporter = LogReporter{Log: d.Log}
	}
	if d.IdleAfter <= 0 {
		d.IdleAfter = 30 * time.Minute
	}
	if d.RotateWithin <= 0 {
		d.RotateWithin = 24 * time.Hour
	}
	if d.BackoffBase <= 0 {
		d.BackoffBase = 5 * time.Second
	}
	return &Service{ServiceDeps: d, locks: map[string]*sync.Mutex{}, reported: map[string]time.Time{}}
}

// lock takes the workspace's lock and returns its unlock.
func (s *Service) lock(workspaceID string) func() {
	s.locksMu.Lock()
	m, ok := s.locks[workspaceID]
	if !ok {
		m = &sync.Mutex{}
		s.locks[workspaceID] = m
	}
	s.locksMu.Unlock()
	m.Lock()
	return m.Unlock
}

func (s *Service) observeProvisioned(begin time.Time) {
	if s.Observer != nil {
		s.Observer.Provisioned(s.Clock.Now().Sub(begin))
	}
}

func (s *Service) observeFailed(reason string) {
	if s.Observer != nil {
		s.Observer.ProvisionFailed(reason)
	}
}

func (s *Service) entitled(workspaceID string) bool {
	return s.Entitlement == nil || s.Entitlement.Entitled(workspaceID)
}

// reportOnce reports a standing condition at most once per reportEvery.
func (s *Service) reportOnce(ctx context.Context, r Report) {
	key := r.Kind + "|" + r.WorkspaceID
	now := s.Clock.Now()
	s.reportMu.Lock()
	last, seen := s.reported[key]
	if seen && now.Sub(last) < reportEvery {
		s.reportMu.Unlock()
		return
	}
	s.reported[key] = now
	s.reportMu.Unlock()
	s.Reporter.Report(ctx, r)
}

// backoff is the pause after the n-th failed attempt: base, then 4x base.
func (s *Service) backoff(n int) time.Duration {
	d := s.BackoffBase
	for i := 1; i < n; i++ {
		d *= 4
	}
	return d
}

// attempt runs f up to maxAttempts times with a growing pause between tries.
func (s *Service) attempt(ctx context.Context, f func() error) error {
	var err error
	for n := 1; n <= maxAttempts; n++ {
		if err = f(); err == nil {
			return nil
		}
		s.Log.Warn("fleet: machine host call failed", "attempt", n, "error", err)
		if n < maxAttempts {
			if serr := s.Clock.Sleep(ctx, s.backoff(n)); serr != nil {
				return serr
			}
		}
	}
	return err
}

// fail marks the node failed, revokes its tokens and reports it. It runs on a
// context that outlives a caller that has gone.
func (s *Service) fail(ctx context.Context, node Node, kind string, cause error) Node {
	ctx = context.WithoutCancel(ctx)
	s.observeFailed(kind)
	if err := s.Store.RevokeTokens(ctx, node.ID); err != nil {
		s.Log.Error("fleet: revoke tokens of a failed node", "error", err)
	}
	if n, err := s.Store.SetStatus(ctx, node.ID, StatusFailed); err != nil {
		s.Log.Error("fleet: mark node failed", "error", err)
	} else {
		node = n
	}
	s.Reporter.Report(ctx, Report{Kind: kind, WorkspaceID: node.WorkspaceID, NodeID: node.ID, Detail: cause.Error()})
	return node
}

// reserve counts the machines that hold a container and, when there is room,
// runs claim while still holding the count, so concurrent callers cannot both
// take the last place.
func (s *Service) reserve(ctx context.Context, workspaceID string, claim func() error) error {
	s.capMu.Lock()
	defer s.capMu.Unlock()
	n, err := s.Store.CountActiveNodes(ctx)
	if err != nil {
		return err
	}
	if n >= s.MaxNodes {
		s.observeFailed(ReportCapReached)
		s.reportOnce(ctx, Report{Kind: ReportCapReached, WorkspaceID: workspaceID, Detail: fmt.Sprintf("%d of %d machines in use", n, s.MaxNodes)})
		return ErrCapReached
	}
	return claim()
}

// Ensure returns the workspace's machine, creating it, or starting it when it
// is stopped. Calls for one workspace run one at a time. A machine that is
// failed or being removed is returned as it is.
func (s *Service) Ensure(ctx context.Context, workspaceID string) (Node, error) {
	defer s.lock(workspaceID)()
	if !s.entitled(workspaceID) {
		s.observeFailed(ReasonNotEntitled)
		node, _, _ := s.Store.NodeByWorkspace(ctx, workspaceID)
		return node, ErrNotEntitled
	}
	node, found, err := s.Store.NodeByWorkspace(ctx, workspaceID)
	if err != nil {
		return Node{}, err
	}
	if !found {
		return s.create(ctx, workspaceID)
	}
	switch node.Status {
	case StatusStopped, StatusStopping:
		return s.start(ctx, node)
	case StatusTerminating:
		return node, ErrTerminating
	}
	return node, nil
}

func (s *Service) create(ctx context.Context, workspaceID string) (Node, error) {
	owner, ok, err := s.Store.WorkspaceOwner(ctx, workspaceID)
	if err != nil {
		return Node{}, err
	}
	if !ok {
		s.observeFailed(ReasonNoOwner)
		return Node{}, ErrNoOwner
	}
	instanceID, err := NewInstanceID()
	if err != nil {
		return Node{}, err
	}
	var node Node
	var created bool
	err = s.reserve(ctx, workspaceID, func() (err error) {
		node, created, err = s.Store.CreateNode(ctx, workspaceID, owner, instanceID, "")
		return err
	})
	if err != nil {
		return Node{}, err
	}
	if !created {
		return node, nil
	}
	begin := s.Clock.Now()
	token, err := s.Store.IssueToken(ctx, node.ID, s.Clock.Now().Add(s.TokenTTL))
	if err != nil {
		s.fail(ctx, node, ReportCreateFailed, err)
		return node, err
	}
	spec := NodeSpec{InstanceID: node.InstanceID, WorkspaceID: workspaceID, Token: token, APIURL: s.APIURL, GatewayURL: s.GatewayURL}
	if err := s.attempt(ctx, func() error { return s.Driver.Create(ctx, spec) }); err != nil {
		return s.fail(ctx, node, ReportCreateFailed, err), fmt.Errorf("%w: %v", ErrProvisionFailed, err)
	}
	s.observeProvisioned(begin)
	return s.launched(ctx, node)
}

// launched records that the machine is starting and counts that as activity.
func (s *Service) launched(ctx context.Context, node Node) (Node, error) {
	ctx = context.WithoutCancel(ctx)
	if err := s.Store.TouchNode(ctx, node.ID, s.Clock.Now()); err != nil {
		s.Log.Error("fleet: touch node", "error", err)
	}
	return s.Store.SetStatus(ctx, node.ID, StatusLaunching)
}

// settle waits until a stopping machine has stopped, and records it.
func (s *Service) settle(ctx context.Context, node Node) (Node, error) {
	for i := 0; i < settleTries; i++ {
		st, err := s.Driver.Status(ctx, node.InstanceID)
		if err != nil {
			return node, err
		}
		if st == StatusStopped {
			return s.Store.SetStatus(ctx, node.ID, StatusStopped)
		}
		if st == StatusRunning {
			// The stop did not happen (the process that began it is gone).
			if err := s.Driver.Stop(ctx, node.InstanceID); err != nil {
				return node, err
			}
		}
		if err := s.Clock.Sleep(ctx, settleEvery); err != nil {
			return node, err
		}
	}
	return node, errNotSettled
}

// start brings a stopped or stopping machine up on a new token. The start is
// the last call: it comes after the machine has settled and its token is new.
func (s *Service) start(ctx context.Context, node Node) (Node, error) {
	var err error
	if node.Status == StatusStopping {
		if node, err = s.settle(ctx, node); err != nil {
			return node, err
		}
	}
	err = s.reserve(ctx, node.WorkspaceID, func() error {
		var serr error
		node, serr = s.Store.SetStatus(ctx, node.ID, StatusLaunching)
		return serr
	})
	if err != nil {
		return node, err
	}
	begin := s.Clock.Now()
	if err := s.Store.RevokeTokens(ctx, node.ID); err != nil {
		return node, err
	}
	token, err := s.Store.IssueToken(ctx, node.ID, s.Clock.Now().Add(s.TokenTTL))
	if err != nil {
		return s.fail(ctx, node, ReportStartFailed, err), err
	}
	err = s.attempt(ctx, func() error {
		if err := s.Driver.SetToken(ctx, node.InstanceID, token); err != nil {
			return err
		}
		return s.Driver.Start(ctx, node.InstanceID)
	})
	if err != nil {
		return s.fail(ctx, node, ReportStartFailed, err), fmt.Errorf("%w: %v", ErrProvisionFailed, err)
	}
	s.observeProvisioned(begin)
	return s.launched(ctx, node)
}

// stop stops the machine and keeps its data.
func (s *Service) stop(ctx context.Context, node Node) error {
	if _, err := s.Store.SetStatus(ctx, node.ID, StatusStopping); err != nil {
		return err
	}
	if err := s.Driver.Stop(ctx, node.InstanceID); err != nil {
		return err
	}
	_, err := s.Store.SetStatus(ctx, node.ID, StatusStopped)
	return err
}

// RemoveForWorkspace removes the workspace's machine and its data, for a
// deleted workspace. Its tokens are revoked first.
func (s *Service) RemoveForWorkspace(ctx context.Context, workspaceID string) error {
	defer s.lock(workspaceID)()
	node, found, err := s.Store.NodeByWorkspace(ctx, workspaceID)
	if err != nil || !found {
		return err
	}
	if _, err := s.Store.SetStatus(ctx, node.ID, StatusTerminating); err != nil {
		return err
	}
	if err := s.Store.RevokeTokens(ctx, node.ID); err != nil {
		return err
	}
	if err := s.Driver.Remove(ctx, node.InstanceID, false); err != nil {
		s.Reporter.Report(ctx, Report{Kind: ReportRemoveFailed, WorkspaceID: workspaceID, NodeID: node.ID, Detail: err.Error()})
		return err
	}
	return s.Store.DeleteNode(ctx, node.ID)
}

// Sweep reconciles every machine with the task queue: it starts a stopped
// machine that has work waiting, stops one that has been idle for IdleAfter or
// whose workspace is no longer entitled, and stops a machine whose token ends
// within RotateWithin once no task is in progress, so the next start signs in
// on a new token. It reads the queue and never writes it. While the queue
// cannot be read, it makes no idle, rotation or start decision, because an
// unreadable queue is not an empty one.
func (s *Service) Sweep(ctx context.Context) {
	nodes, err := s.Store.ListAllNodes(ctx)
	if err != nil {
		s.Log.Error("fleet: list nodes", "error", err)
		return
	}
	var work map[string]Work
	queueOK := s.Queue != nil && s.Queue.Available()
	if !queueOK {
		s.reportOnce(ctx, Report{Kind: ReportQueueUnavailable, Detail: "the task queue is not configured; machines are not stopped for idleness or started for work"})
	} else {
		ids := make([]string, 0, len(nodes))
		for _, n := range nodes {
			ids = append(ids, n.WorkspaceID)
		}
		if work, err = s.Queue.Work(ctx, ids); err != nil {
			s.Log.Error("fleet: read the task queue", "error", err)
			queueOK = false
		}
	}
	for _, n := range nodes {
		if ctx.Err() != nil {
			return
		}
		s.sweepNode(ctx, n.WorkspaceID, work[n.WorkspaceID], queueOK)
	}
}

func (s *Service) sweepNode(ctx context.Context, workspaceID string, w Work, queueOK bool) {
	defer s.lock(workspaceID)()
	node, found, err := s.Store.NodeByWorkspace(ctx, workspaceID)
	if err != nil || !found {
		return
	}
	log := s.Log.With("workspace_id", workspaceID, "node_id", node.ID)
	switch node.Status {
	case StatusFailed, StatusTerminating, StatusPending:
		return
	}
	if node, err = s.reconcile(ctx, node); err != nil {
		log.Warn("fleet: read machine status", "error", err)
		return
	}
	if !s.entitled(workspaceID) {
		if node.Status == StatusRunning || node.Status == StatusLaunching {
			if err := s.stop(ctx, node); err != nil {
				log.Error("fleet: stop a machine without entitlement", "error", err)
			}
		}
		return
	}
	if !queueOK {
		return
	}
	now := s.Clock.Now()
	if w.Queued > 0 || w.Running > 0 {
		if err := s.Store.TouchNode(ctx, node.ID, now); err != nil {
			log.Error("fleet: touch node", "error", err)
		}
		node.LastActiveAt = now
	}
	switch node.Status {
	case StatusStopped, StatusStopping:
		if w.Queued > 0 {
			if _, err := s.start(ctx, node); err != nil {
				log.Warn("fleet: start for waiting work", "error", err)
			}
		}
	case StatusRunning, StatusLaunching:
		last := node.LastActiveAt
		if w.LastActivity.After(last) {
			last = w.LastActivity
		}
		idle := w.Queued == 0 && w.Running == 0 && now.Sub(last) >= s.IdleAfter
		rotate := w.Running == 0 && s.tokenEnding(ctx, node, now)
		if !idle && !rotate {
			return
		}
		if err := s.stop(ctx, node); err != nil {
			log.Error("fleet: stop a machine", "error", err)
			return
		}
		if w.Queued > 0 {
			node.Status = StatusStopped
			if _, err := s.start(ctx, node); err != nil {
				log.Warn("fleet: restart on a new token", "error", err)
			}
		}
	}
}

// tokenEnding reports whether the node has no live token, or its latest one ends
// within RotateWithin.
func (s *Service) tokenEnding(ctx context.Context, node Node, now time.Time) bool {
	exp, ok, err := s.Store.TokenExpiry(ctx, node.ID)
	if err != nil {
		s.Log.Error("fleet: read token expiry", "error", err)
		return false
	}
	return !ok || exp.Sub(now) <= s.RotateWithin
}

// reconcile brings the stored status in line with the container: a launching
// machine whose container runs is running, and a machine whose container has
// stopped on its own is stopped.
func (s *Service) reconcile(ctx context.Context, node Node) (Node, error) {
	if node.Status == StatusStopped {
		return node, nil
	}
	st, err := s.Driver.Status(ctx, node.InstanceID)
	if err != nil {
		return node, err
	}
	switch {
	case node.Status == StatusLaunching && st == StatusRunning:
		return s.Store.SetStatus(ctx, node.ID, StatusRunning)
	case (node.Status == StatusLaunching || node.Status == StatusRunning || node.Status == StatusStopping) && st == StatusStopped:
		return s.Store.SetStatus(ctx, node.ID, StatusStopped)
	}
	return node, nil
}

// Run calls Sweep every interval until ctx ends.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}
