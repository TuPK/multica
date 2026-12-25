package service

import (
	"bytes"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/pkg/taskfailure"
)

// The project watch (docs/specs/project-watch) does not list the ways work can stall. It
// lists the reasons an open issue may stand still; an issue that can prove none of them
// is stalled, whatever the cause.

type watchState string

const (
	watchLive    watchState = "live"    // it runs, or waits for something that will come
	watchBehind  watchState = "behind"  // it waits for the issue in Root, which does not move
	watchPerson  watchState = "person"  // only a person can move it
	watchStalled watchState = "stalled" // nothing will move it
	watchParked  watchState = "parked"  // backlog nobody started and nobody waits for
)

type watchKind string

const (
	watchRunFailedInfra     watchKind = "run_failed_infra"
	watchReleaseMissed      watchKind = "release_missed"
	watchRunFailed          watchKind = "run_failed"
	watchRunEndedOpen       watchKind = "run_ended_open"
	watchHeadNotStarted     watchKind = "head_not_started"
	watchWaitCycle          watchKind = "wait_cycle"
	watchWakeDead           watchKind = "wake_dead"
	watchNoRunner           watchKind = "no_runner"
	watchRequestOpen        watchKind = "request_open"
	watchUnknown            watchKind = "unknown"
	watchBudgetHold         watchKind = "budget_hold"
	watchRuntimeOffline     watchKind = "runtime_offline"
	watchRunTooLong         watchKind = "run_too_long"
	watchQueueNotClaimed    watchKind = "queue_not_claimed"
	watchLongDeferral       watchKind = "long_deferral"
	watchChurn              watchKind = "churn"
	watchPersonAssigned     watchKind = "person_assigned"
	watchUnassigned         watchKind = "unassigned"
	watchProposalPending    watchKind = "proposal_pending"
	watchAppActionPending   watchKind = "app_action_pending"
	watchRequestReview      watchKind = "request_review"
	watchCancelledByPerson  watchKind = "cancelled_by_person"
	watchWaitsOnHeldProject watchKind = "waits_on_held_project"
)

const (
	watchRunMax         = 12 * time.Hour
	watchQueueMax       = 30 * time.Minute
	watchDeferralMax    = 6 * time.Hour
	watchTimerSlack     = 5 * time.Minute
	watchTimerMax       = 72 * time.Hour
	watchEventMax       = 24 * time.Hour
	watchChurnRuns      = 6
	watchChurnSpan      = 24 * time.Hour
	watchPlanReadyState = "plan_ready"
)

// watchRun is one run of an issue. A zero time means the run has none.
type watchRun struct {
	ID                                          pgtype.UUID
	Status, FailureReason                       string
	CreatedAt, StartedAt, CompletedAt, FireAt   time.Time
	RuntimeOnline, AgentBusy, OtherRunOnRuntime bool
	BudgetHeld, QuietHeld                       bool // the claim gate refuses it: no budget, or quiet hours
	CancelledByPerson                           bool
	FromWatch                                   bool // the watch itself started it
}

// watchWakeup is a wakeup a person or an agent set. System rules and stalled rules are
// left out: they never prove by themselves that work goes on.
type watchWakeup struct {
	Timer, Recurring, Enabled      bool
	NextFireAt, ExpiresAt, ArmedAt time.Time // ArmedAt: when it was set or last fired
	WakesOnTimeout                 bool
	WaitsOn                        pgtype.UUID // the issue an other_issue condition names
}

// watchIssue is one open issue. The waits name open issues only.
type watchIssue struct {
	ID                                pgtype.UUID
	Status                            string
	Backlog, RunQueued, RoomBusy      bool
	ProjectHeld                       bool // no watched project covers the issue
	AssigneeType                      string
	RunnerUsable                      bool
	ProposalPending, AppActionPending bool
	BlockedBy, RunAfter, Children     []pgtype.UUID
	DepsClosedAt                      time.Time // when the last thing it waited for closed
	EndedSinceChange                  int       // runs that ended since its status last changed
	FirstEndedSinceChange             time.Time
	Active                            []watchRun
	Last                              *watchRun // the run that ended last
	Wakeups                           []watchWakeup
}

type watchSnapshot struct {
	Issues            map[pgtype.UUID]watchIssue // also the issues outside the project that it waits for
	InProject         map[pgtype.UUID]bool
	Requests          map[pgtype.UUID]bool
	LastIssueClosedAt time.Time
}

type watchResult struct {
	State  watchState
	Kind   watchKind   // empty while live without a warning, behind or parked
	Root   pgtype.UUID // the issue that must move first, when State is watchBehind
	Behind int         // how many issues of the project are behind this one
}

// watchInfraFailures are failures of the platform or the provider. They say nothing
// about the work, so running it again is the whole remedy.
var watchInfraFailures = map[string]bool{
	taskfailure.ReasonRuntimeOffline.String():                   true,
	taskfailure.ReasonRuntimeRecovery.String():                  true,
	taskfailure.ReasonRuntimeReconnectTimeout.String():          true,
	taskfailure.ReasonQueuedExpired.String():                    true,
	taskfailure.ReasonTimeout.String():                          true,
	taskfailure.ReasonSkillBundleUnavailable.String():           true,
	taskfailure.ReasonAgentProviderNetwork.String():             true,
	taskfailure.ReasonAgentProviderServerError.String():         true,
	taskfailure.ReasonAgentProviderCapacityOrRateLimit.String(): true,
	taskfailure.ReasonAgentProviderQuotaLimit.String():          true,
	"codex_semantic_inactivity":                                 true,
}

type watchClassifier struct {
	snap   watchSnapshot
	now    time.Time
	wanted map[pgtype.UUID]bool // parked issues that other work waits for
	done   map[pgtype.UUID]watchResult
	stack  []pgtype.UUID
	cycle  map[pgtype.UUID]pgtype.UUID // member of a wait cycle -> its root
}

// watchPending marks a request whose verdict depends on the rest of the project, and
// everything that waits for it. It never leaves classifyProject.
const watchPending watchState = "pending"

// classifyProject gives every issue of the snapshot exactly one verdict.
func classifyProject(snap watchSnapshot, now time.Time) map[pgtype.UUID]watchResult {
	c := &watchClassifier{snap: snap, now: now, wanted: map[pgtype.UUID]bool{},
		done: map[pgtype.UUID]watchResult{}, cycle: map[pgtype.UUID]pgtype.UUID{}}
	ids := make([]pgtype.UUID, 0, len(snap.Issues))
	for id := range snap.Issues {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, compareWatchIDs)
	c.findWanted(ids)
	for _, id := range ids {
		c.visit(id)
	}
	c.settleRequests(ids)
	for _, id := range ids {
		r := c.done[id]
		if r.State == watchLive && r.Kind == "" && c.churns(snap.Issues[id]) {
			r.Kind = watchChurn
			c.done[id] = r
		}
		if r.State == watchBehind && snap.InProject[id] {
			root := c.done[r.Root]
			root.Behind++
			c.done[r.Root] = root
		}
	}
	return c.done
}

func compareWatchIDs(a, b pgtype.UUID) int { return bytes.Compare(a.Bytes[:], b.Bytes[:]) }

// findWanted marks parked issues that unparked work waits for, through any chain.
func (c *watchClassifier) findWanted(ids []pgtype.UUID) {
	todo := []pgtype.UUID{}
	for _, id := range ids {
		if !c.parked(c.snap.Issues[id]) {
			todo = append(todo, id)
		}
	}
	for len(todo) > 0 {
		issue := c.snap.Issues[todo[0]]
		todo = todo[1:]
		if _, settled := c.own(issue); settled {
			continue
		}
		for _, dep := range c.waits(issue) {
			if c.parked(c.snap.Issues[dep]) {
				c.wanted[dep] = true
				todo = append(todo, dep)
			}
		}
	}
}

func (c *watchClassifier) parked(i watchIssue) bool {
	return i.Backlog && !i.RunQueued && i.Last == nil && len(i.Active) == 0 && !c.wanted[i.ID]
}

// waits lists the open issues this one waits for, in a fixed order.
func (c *watchClassifier) waits(i watchIssue) []pgtype.UUID {
	deps := slices.Clone(i.BlockedBy)
	if i.RunQueued {
		deps = append(deps, i.RunAfter...)
	}
	for _, w := range i.Wakeups {
		if w.Enabled && w.WaitsOn.Valid {
			deps = append(deps, w.WaitsOn)
		}
	}
	// A parked sub-issue does not hold its parent while another one is in work, and never
	// holds a request: starting it is the lead's next step, not something to wait for.
	started := []pgtype.UUID{}
	for _, child := range i.Children {
		if !c.neverStarted(child) {
			started = append(started, child)
		}
	}
	if len(started) > 0 || c.snap.Requests[i.ID] {
		deps = append(deps, started...)
	} else {
		deps = append(deps, i.Children...)
	}
	deps = slices.DeleteFunc(deps, func(id pgtype.UUID) bool { _, open := c.snap.Issues[id]; return !open })
	slices.SortFunc(deps, compareWatchIDs)
	return slices.Compact(deps)
}

func (c *watchClassifier) neverStarted(id pgtype.UUID) bool {
	i := c.snap.Issues[id]
	return i.Backlog && !i.RunQueued && i.Last == nil && len(i.Active) == 0
}

// own is the verdict of an issue's own runs and of the people it waits for. It comes
// before anything the issue waits for.
func (c *watchClassifier) own(i watchIssue) (watchResult, bool) {
	if len(i.Active) > 0 {
		return c.active(i.Active), true
	}
	switch {
	case i.ProposalPending:
		return watchResult{State: watchPerson, Kind: watchProposalPending}, true
	case i.AppActionPending:
		return watchResult{State: watchPerson, Kind: watchAppActionPending}, true
	case c.parked(i):
		return watchResult{State: watchParked}, true
	}
	return watchResult{}, false
}

// active judges the unfinished runs: the best one decides.
func (c *watchClassifier) active(runs []watchRun) watchResult {
	best, rank := watchResult{}, 99
	for _, run := range runs {
		r := c.run(run)
		order := map[watchKind]int{"": 0, watchLongDeferral: 1, watchRunTooLong: 2, watchBudgetHold: 3, watchRuntimeOffline: 4, watchQueueNotClaimed: 5}[r.Kind]
		if order < rank {
			best, rank = r, order
		}
	}
	return best
}

func (c *watchClassifier) run(r watchRun) watchResult {
	live := watchResult{State: watchLive}
	since := r.CreatedAt
	switch r.Status {
	case "running", "dispatched":
		if r.StartedAt.After(since) {
			since = r.StartedAt
		}
		if c.now.Sub(since) > watchRunMax {
			live.Kind = watchRunTooLong
		}
		return live
	case "deferred":
		if r.FireAt.After(c.now) {
			if r.FireAt.Sub(c.now) > watchDeferralMax {
				live.Kind = watchLongDeferral
			}
			return live
		}
	case "waiting_local_directory":
		if r.StartedAt.After(since) {
			since = r.StartedAt
		}
		if r.OtherRunOnRuntime {
			return live
		}
	}
	// A deferred run queues from the moment it was due.
	if r.FireAt.After(since) {
		since = r.FireAt
	}
	switch {
	case r.BudgetHeld:
		return watchResult{State: watchPerson, Kind: watchBudgetHold}
	case c.now.Sub(since) <= watchQueueMax || r.AgentBusy:
		return live
	case !r.RuntimeOnline:
		return watchResult{State: watchPerson, Kind: watchRuntimeOffline}
	case r.QuietHeld:
		return live
	}
	return watchResult{State: watchPerson, Kind: watchQueueNotClaimed}
}

func (c *watchClassifier) visit(id pgtype.UUID) watchResult {
	if r, ok := c.done[id]; ok {
		return r
	}
	issue := c.snap.Issues[id]
	if r, settled := c.own(issue); settled {
		c.done[id] = r
		return r
	}
	c.stack = append(c.stack, id)
	deps := c.waits(issue)
	results := make([]watchResult, len(deps))
	for n, dep := range deps {
		if at := slices.Index(c.stack, dep); at >= 0 {
			c.markCycle(c.stack[at:])
			continue
		}
		results[n] = c.visit(dep)
	}
	c.stack = c.stack[:len(c.stack)-1]

	var r watchResult
	if root, ok := c.cycle[id]; ok {
		r = watchResult{State: watchBehind, Root: root}
		if root == id {
			r = watchResult{State: watchStalled, Kind: watchWaitCycle}
		}
	} else if waiting, ok := c.combine(id, deps, results); ok {
		r = waiting
	} else {
		r = c.alone(issue)
	}
	c.done[id] = r
	return r
}

// markCycle gives every issue of a cycle one root. Cycles that share an issue share it.
func (c *watchClassifier) markCycle(members []pgtype.UUID) {
	root := slices.MinFunc(members, compareWatchIDs)
	for _, id := range members {
		if known, ok := c.cycle[id]; ok {
			root = known
			break
		}
	}
	for _, id := range members {
		if _, ok := c.cycle[id]; !ok {
			c.cycle[id] = root
		}
	}
}

// combine is the verdict of an issue that waits for others. All of them must close, so
// one that does not move decides, before one that waits for a person.
func (c *watchClassifier) combine(id pgtype.UUID, deps []pgtype.UUID, results []watchResult) (watchResult, bool) {
	best, rank := watchResult{}, 99
	for n, dep := range deps {
		r := results[n]
		// Nobody reports work outside the project that no watched project covers, or that its
		// own project keeps parked, so the issue that waits for it is reported instead.
		if r.State != watchLive && !c.snap.InProject[dep] && c.snap.InProject[id] && (c.snap.Issues[dep].ProjectHeld || c.neverStarted(dep)) {
			r, dep = watchResult{State: watchPerson, Kind: watchWaitsOnHeldProject}, pgtype.UUID{}
		}
		order := 3
		switch root := c.rootOf(dep, r); {
		case !dep.Valid:
			order = 1
		case r.State == watchLive:
		case c.done[root].State == watchPerson:
			order, r = 1, watchResult{State: watchBehind, Root: root}
		case r.State == watchPending || c.done[root].State == watchPending:
			order, r = 2, watchResult{State: watchPending, Root: root}
		default:
			order, r = 0, watchResult{State: watchBehind, Root: root}
		}
		if order < rank {
			best, rank = r, order
		}
	}
	if best.State == watchLive {
		best = watchResult{State: watchLive}
	}
	return best, len(deps) > 0
}

func (c *watchClassifier) rootOf(id pgtype.UUID, r watchResult) pgtype.UUID {
	if r.Root.Valid {
		return r.Root
	}
	return id
}

// alone is the verdict of an issue that waits for no other issue.
func (c *watchClassifier) alone(i watchIssue) watchResult {
	if i.RunQueued && i.RoomBusy {
		return watchResult{State: watchLive}
	}
	if r, ok := c.wakeups(i.Wakeups); ok {
		return r
	}
	switch {
	case i.AssigneeType == "member":
		return watchResult{State: watchPerson, Kind: watchPersonAssigned}
	case i.AssigneeType == "" && i.Last == nil:
		// A person may keep it for later. Work that ran and lost its assignee is stalled.
		return watchResult{State: watchPerson, Kind: watchUnassigned}
	case i.Last != nil && i.Last.CancelledByPerson:
		return watchResult{State: watchPerson, Kind: watchCancelledByPerson}
	case c.snap.Requests[i.ID]:
		return watchResult{State: watchPending}
	}
	return c.stalled(i)
}

func (c *watchClassifier) wakeups(list []watchWakeup) (watchResult, bool) {
	long := false
	for _, w := range list {
		switch {
		case !w.Enabled || w.WaitsOn.Valid:
		case w.Timer:
			if w.NextFireAt.IsZero() || c.now.Sub(w.NextFireAt) >= watchTimerSlack {
				continue
			}
			if w.Recurring || w.NextFireAt.Sub(c.now) <= watchTimerMax {
				return watchResult{State: watchLive}, true
			}
			long = true
		case w.ExpiresAt.After(c.now) && w.WakesOnTimeout,
			(w.ExpiresAt.IsZero() || w.ExpiresAt.After(c.now)) && c.now.Sub(w.ArmedAt) < watchEventMax:
			return watchResult{State: watchLive}, true
		}
	}
	return watchResult{State: watchLive, Kind: watchLongDeferral}, long
}

func (c *watchClassifier) stalled(i watchIssue) watchResult {
	kind := watchUnknown
	switch {
	case !i.RunnerUsable:
		kind = watchNoRunner
	case !i.DepsClosedAt.IsZero() && (i.Last == nil || i.DepsClosedAt.After(i.Last.CompletedAt)):
		kind = watchReleaseMissed
	case i.Last == nil:
		kind = watchHeadNotStarted
	case i.Last.Status == "failed" && watchInfraFailures[i.Last.FailureReason]:
		kind = watchRunFailedInfra
	case i.Last.Status == "failed" || i.Last.Status == "cancelled":
		kind = watchRunFailed
	case len(i.Wakeups) > 0:
		kind = watchWakeDead
	case i.Last.Status == "completed":
		kind = watchRunEndedOpen
	}
	return watchResult{State: watchStalled, Kind: kind}
}

// settleRequests gives the requests their verdict. A request is fine while other work of
// the project moves. Work that waits for a request says nothing about it.
func (c *watchClassifier) settleRequests(ids []pgtype.UUID) {
	settled := map[pgtype.UUID]watchResult{}
	for _, id := range ids {
		if c.done[id].State != watchPending || c.done[id].Root.Valid {
			continue
		}
		var live, stuck, person pgtype.UUID
		for _, other := range ids {
			r := c.done[other]
			if other == id || !c.snap.InProject[other] || r.State == watchParked || r.State == watchPending {
				continue
			}
			root := c.rootOf(other, r)
			switch {
			case r.State == watchLive:
				live = other
			case c.done[root].State == watchPerson && !person.Valid:
				person = root
			case c.done[root].State == watchStalled && !stuck.Valid:
				stuck = root
			}
		}
		switch {
		case live.Valid:
			settled[id] = watchResult{State: watchLive}
		case stuck.Valid:
			settled[id] = watchResult{State: watchBehind, Root: stuck}
		case person.Valid:
			settled[id] = watchResult{State: watchBehind, Root: person}
		default:
			settled[id] = c.lastRequest(c.snap.Issues[id])
		}
	}
	for _, id := range ids {
		r := c.done[id]
		if r.State != watchPending || !r.Root.Valid {
			continue
		}
		switch root := settled[r.Root]; root.State {
		case watchLive:
			c.done[id] = watchResult{State: watchLive}
		case watchBehind:
			c.done[id] = root
		default:
			c.done[id] = watchResult{State: watchBehind, Root: r.Root}
		}
	}
	for id, r := range settled {
		c.done[id] = r
	}
}

// lastRequest judges a request with no other work left in its project.
func (c *watchClassifier) lastRequest(i watchIssue) watchResult {
	if i.Status == watchPlanReadyState || i.Status == "in_review" {
		return watchResult{State: watchPerson, Kind: watchRequestReview}
	}
	if r := c.stalled(i); r.Kind == watchRunFailedInfra || r.Kind == watchNoRunner {
		return r
	}
	return watchResult{State: watchStalled, Kind: watchRequestOpen}
}

// churns reports an issue that keeps running while nothing in the project moves.
func (c *watchClassifier) churns(i watchIssue) bool {
	return i.EndedSinceChange >= watchChurnRuns && c.now.Sub(i.FirstEndedSinceChange) >= watchChurnSpan &&
		c.snap.LastIssueClosedAt.Before(i.FirstEndedSinceChange)
}
