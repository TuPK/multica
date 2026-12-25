package service

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/pkg/taskfailure"
)

var watchNow = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return watchNow.Add(-d) }
func in(d time.Duration) time.Time  { return watchNow.Add(d) }

func wid(n int) pgtype.UUID {
	id := pgtype.UUID{Valid: true}
	id.Bytes[14], id.Bytes[15] = byte(n>>8), byte(n)
	return id
}

func wids(ns ...int) []pgtype.UUID {
	out := make([]pgtype.UUID, len(ns))
	for i, n := range ns {
		out[i] = wid(n)
	}
	return out
}

// watchSnap builds a snapshot from issues numbered from 1. Every issue starts as an
// agent's in-progress work with a usable runner and no run.
func watchSnap(edits ...func(*watchIssue)) watchSnapshot {
	snap := watchSnapshot{Issues: map[pgtype.UUID]watchIssue{}, InProject: map[pgtype.UUID]bool{}, Requests: map[pgtype.UUID]bool{}}
	for i, edit := range edits {
		issue := watchIssue{ID: wid(i + 1), Status: "in_progress", AssigneeType: "agent", RunnerUsable: true}
		edit(&issue)
		snap.Issues[issue.ID] = issue
		snap.InProject[issue.ID] = true
	}
	return snap
}

func active(r watchRun) func(*watchIssue) {
	return func(i *watchIssue) { i.Active = append(i.Active, r) }
}

func running(i *watchIssue) {
	i.Active = append(i.Active, watchRun{Status: "running", StartedAt: ago(time.Hour), CreatedAt: ago(time.Hour), RuntimeOnline: true})
}

func ended(i *watchIssue) {
	i.Last = &watchRun{Status: "completed", CompletedAt: ago(time.Hour)}
}

func last(r watchRun) func(*watchIssue) {
	r.CompletedAt = ago(time.Hour)
	return func(i *watchIssue) { i.Last = &r }
}

func parked(i *watchIssue) { i.Status, i.Backlog = "backlog", true }

func wakeup(w watchWakeup) func(*watchIssue) {
	return func(i *watchIssue) { ended(i); w.Enabled = true; i.Wakeups = append(i.Wakeups, w) }
}

func with(edits ...func(*watchIssue)) func(*watchIssue) {
	return func(i *watchIssue) {
		for _, e := range edits {
			e(i)
		}
	}
}

func queuedAfter(ns ...int) func(*watchIssue) {
	return func(i *watchIssue) { parked(i); i.RunQueued = true; i.RunAfter = wids(ns...) }
}

func TestClassifyOneIssue(t *testing.T) {
	queued := func(age time.Duration, edit func(*watchRun)) func(*watchIssue) {
		r := watchRun{Status: "queued", CreatedAt: ago(age), RuntimeOnline: true}
		if edit != nil {
			edit(&r)
		}
		return active(r)
	}
	deferred := func(fire time.Time) func(*watchIssue) {
		return active(watchRun{Status: "deferred", CreatedAt: ago(time.Hour), FireAt: fire, RuntimeOnline: true})
	}
	localDir := func(age time.Duration, other bool) func(*watchIssue) {
		return active(watchRun{Status: "waiting_local_directory", CreatedAt: ago(age), StartedAt: ago(age), RuntimeOnline: true, OtherRunOnRuntime: other})
	}
	churn := func(ended int, first, closed time.Duration) func(*watchIssue) {
		return func(i *watchIssue) {
			running(i)
			i.EndedSinceChange, i.FirstEndedSinceChange = ended, ago(first)
		}
	}
	for _, tc := range []struct {
		name  string
		edit  func(*watchIssue)
		state watchState
		kind  watchKind
	}{
		{"L1 running", running, watchLive, ""},
		{"L1 running 11h59", active(watchRun{Status: "running", StartedAt: ago(12*time.Hour - time.Minute)}), watchLive, ""},
		{"P3 running 12h01", active(watchRun{Status: "running", StartedAt: ago(12*time.Hour + time.Minute)}), watchLive, watchRunTooLong},
		{"L2 queued 29m", queued(29*time.Minute, nil), watchLive, ""},
		{"P4 queued 31m", queued(31*time.Minute, nil), watchPerson, watchQueueNotClaimed},
		{"L2 queued behind the agent's other run", queued(5*time.Hour, func(r *watchRun) { r.AgentBusy = true }), watchLive, ""},
		{"L2 queued in quiet hours", queued(5*time.Hour, func(r *watchRun) { r.QuietHeld = true }), watchLive, ""},
		{"L2 queued 29m, runtime gone", queued(29*time.Minute, func(r *watchRun) { r.RuntimeOnline = false }), watchLive, ""},
		{"P2 queued 31m, runtime gone", queued(31*time.Minute, func(r *watchRun) { r.RuntimeOnline = false }), watchPerson, watchRuntimeOffline},
		{"P2 runtime gone in quiet hours", queued(31*time.Minute, func(r *watchRun) { r.RuntimeOnline = false; r.QuietHeld = true }), watchPerson, watchRuntimeOffline},
		{"P1 out of budget at once", queued(time.Minute, func(r *watchRun) { r.BudgetHeld = true }), watchPerson, watchBudgetHold},
		{"L3 deferred 5h59", deferred(in(6*time.Hour - time.Minute)), watchLive, ""},
		{"P5 deferred 6h01", deferred(in(6*time.Hour + time.Minute)), watchLive, watchLongDeferral},
		{"L3 due 29m ago", deferred(ago(29 * time.Minute)), watchLive, ""},
		{"L3 due 31m ago", deferred(ago(31 * time.Minute)), watchPerson, watchQueueNotClaimed},
		{"L4 waiting for the folder", localDir(5*time.Hour, true), watchLive, ""},
		{"L4 folder free 29m", localDir(29*time.Minute, false), watchLive, ""},
		{"L4 folder free 31m", localDir(31*time.Minute, false), watchPerson, watchQueueNotClaimed},
		{"L5 yields the room", func(i *watchIssue) { queuedAfter()(i); i.RoomBusy = true }, watchLive, ""},
		{"L7 timer ahead", wakeup(watchWakeup{Timer: true, NextFireAt: in(time.Hour)}), watchLive, ""},
		{"L7 due 4m ago", wakeup(watchWakeup{Timer: true, NextFireAt: ago(4 * time.Minute)}), watchLive, ""},
		{"S7 due 6m ago", wakeup(watchWakeup{Timer: true, NextFireAt: ago(6 * time.Minute)}), watchStalled, watchWakeDead},
		{"L7 once in 71h", wakeup(watchWakeup{Timer: true, NextFireAt: in(71 * time.Hour)}), watchLive, ""},
		{"P5 once in 73h", wakeup(watchWakeup{Timer: true, NextFireAt: in(73 * time.Hour)}), watchLive, watchLongDeferral},
		{"L7 repeating in 73h", wakeup(watchWakeup{Timer: true, Recurring: true, NextFireAt: in(73 * time.Hour)}), watchLive, ""},
		{"L8 event with a deadline", wakeup(watchWakeup{ArmedAt: ago(48 * time.Hour), ExpiresAt: in(time.Hour), WakesOnTimeout: true}), watchLive, ""},
		{"S7 event past its deadline", wakeup(watchWakeup{ArmedAt: ago(48 * time.Hour), ExpiresAt: ago(time.Hour), WakesOnTimeout: true}), watchStalled, watchWakeDead},
		{"S7 event that ends silently", wakeup(watchWakeup{ArmedAt: ago(48 * time.Hour), ExpiresAt: in(time.Hour)}), watchStalled, watchWakeDead},
		{"L8 event without a deadline 23h59", wakeup(watchWakeup{ArmedAt: ago(24*time.Hour - time.Minute)}), watchLive, ""},
		{"S7 event without a deadline 24h01", wakeup(watchWakeup{ArmedAt: ago(24*time.Hour + time.Minute)}), watchStalled, watchWakeDead},
		{"S7 disabled wakeup", func(i *watchIssue) { ended(i); i.Wakeups = []watchWakeup{{Timer: true, NextFireAt: in(time.Hour)}} }, watchStalled, watchWakeDead},
		{"H1 a member's issue", func(i *watchIssue) { i.AssigneeType = "member" }, watchPerson, watchPersonAssigned},
		{"H2 proposal", func(i *watchIssue) { ended(i); i.ProposalPending = true }, watchPerson, watchProposalPending},
		{"H3 app action", func(i *watchIssue) { ended(i); i.AppActionPending = true }, watchPerson, watchAppActionPending},
		{"H5 a person stopped the run", last(watchRun{Status: "cancelled", CancelledByPerson: true}), watchPerson, watchCancelledByPerson},
		{"S1 runtime failure", last(watchRun{Status: "failed", FailureReason: taskfailure.ReasonRuntimeOffline.String()}), watchStalled, watchRunFailedInfra},
		{"S1 quota", last(watchRun{Status: "failed", FailureReason: taskfailure.ReasonAgentProviderQuotaLimit.String()}), watchStalled, watchRunFailedInfra},
		{"S2 released but no run", func(i *watchIssue) { ended(i); i.DepsClosedAt = ago(30 * time.Minute) }, watchStalled, watchReleaseMissed},
		{"S2 released, never ran", func(i *watchIssue) { i.DepsClosedAt = ago(30 * time.Minute) }, watchStalled, watchReleaseMissed},
		{"S4 released before the last run", func(i *watchIssue) { ended(i); i.DepsClosedAt = ago(2 * time.Hour) }, watchStalled, watchRunEndedOpen},
		{"S3 agent failure", last(watchRun{Status: "failed", FailureReason: "agent_error"}), watchStalled, watchRunFailed},
		{"S3 cancelled by the platform", last(watchRun{Status: "cancelled"}), watchStalled, watchRunFailed},
		{"S4 ended and open", ended, watchStalled, watchRunEndedOpen},
		{"S5 never started", func(*watchIssue) {}, watchStalled, watchHeadNotStarted},
		{"S8 its agent cannot run", func(i *watchIssue) { i.RunnerUsable = false }, watchStalled, watchNoRunner},
		{"S8 it ran and lost its assignee", func(i *watchIssue) { ended(i); i.AssigneeType, i.RunnerUsable = "", false }, watchStalled, watchNoRunner},
		{"H6 never given to anybody", func(i *watchIssue) { i.AssigneeType, i.RunnerUsable = "", false }, watchPerson, watchUnassigned},
		{"S10 anything else", last(watchRun{Status: "something_new"}), watchStalled, watchUnknown},
		{"parked", parked, watchParked, ""},
		{"parked for a person", func(i *watchIssue) { parked(i); i.AssigneeType = "member" }, watchParked, ""},
		{"backlog that already ran", with(parked, ended), watchStalled, watchRunEndedOpen},
		{"P6 six runs, 24h01, nothing moved", churn(6, 24*time.Hour+time.Minute, 0), watchLive, watchChurn},
		{"P6 five runs", churn(5, 48*time.Hour, 0), watchLive, ""},
		{"P6 six runs in 23h59", churn(6, 24*time.Hour-time.Minute, 0), watchLive, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyProject(watchSnap(tc.edit), watchNow)[wid(1)]
			if got.State != tc.state || got.Kind != tc.kind {
				t.Errorf("got %s/%s, want %s/%s", got.State, got.Kind, tc.state, tc.kind)
			}
		})
	}
}

func TestClassifyChurnStopsWhenTheProjectMoves(t *testing.T) {
	snap := watchSnap(func(i *watchIssue) {
		running(i)
		i.EndedSinceChange, i.FirstEndedSinceChange = 9, ago(48*time.Hour)
	})
	snap.LastIssueClosedAt = ago(time.Hour)
	if got := classifyProject(snap, watchNow)[wid(1)]; got.Kind != "" {
		t.Errorf("kind = %s for a project that closed an issue an hour ago", got.Kind)
	}
}

func TestClassifyAnyLiveRunIsEnough(t *testing.T) {
	snap := watchSnap(with(running, active(watchRun{Status: "queued", CreatedAt: ago(9 * time.Hour)})))
	if got := classifyProject(snap, watchNow)[wid(1)]; got.State != watchLive || got.Kind != "" {
		t.Errorf("got %s/%s, want live", got.State, got.Kind)
	}
}

type watchWant struct {
	state watchState
	kind  watchKind
	root  int
}

func TestClassifyProjects(t *testing.T) {
	blocked := func(ns ...int) func(*watchIssue) {
		return func(i *watchIssue) { i.Status = "blocked"; i.BlockedBy = wids(ns...) }
	}
	children := func(ns ...int) func(*watchIssue) {
		return func(i *watchIssue) { ended(i); i.Children = wids(ns...) }
	}
	waitsOn := func(n int) func(*watchIssue) {
		return wakeup(watchWakeup{WaitsOn: wid(n), ArmedAt: ago(90 * time.Hour)})
	}
	member := func(i *watchIssue) { i.AssigneeType = "member" }
	status := func(s string) func(*watchIssue) { return func(i *watchIssue) { ended(i); i.Status = s } }
	live, held := watchWant{watchLive, "", 0}, watchWant{watchPerson, watchWaitsOnHeldProject, 0}
	for _, tc := range []struct {
		name     string
		issues   []func(*watchIssue)
		requests []int
		external []int
		want     []watchWant
	}{
		{"a request needs no wakeup while work runs", []func(*watchIssue){ended, running}, []int{1}, nil, []watchWant{live, live}},
		{"a request waits behind stalled work", []func(*watchIssue){ended, ended}, []int{1}, nil,
			[]watchWant{{watchBehind, "", 2}, {watchStalled, watchRunEndedOpen, 0}}},
		{"a request with one stalled and one running issue", []func(*watchIssue){ended, ended, running}, []int{1}, nil,
			[]watchWant{live, {watchStalled, watchRunEndedOpen, 0}, live}},
		{"S9 nothing else is open", []func(*watchIssue){ended}, []int{1}, nil, []watchWant{{watchStalled, watchRequestOpen, 0}}},
		{"S9 only parked work is left", []func(*watchIssue){ended, parked}, []int{1}, nil,
			[]watchWant{{watchStalled, watchRequestOpen, 0}, {watchParked, "", 0}}},
		{"S9 only parked sub-issues are left", []func(*watchIssue){children(2), parked}, []int{1}, nil,
			[]watchWant{{watchStalled, watchRequestOpen, 0}, {watchParked, "", 0}}},
		{"H4 plan waits for approval", []func(*watchIssue){status("plan_ready"), parked}, []int{1}, nil,
			[]watchWant{{watchPerson, watchRequestReview, 0}, {watchParked, "", 0}}},
		{"H4 finished request in review", []func(*watchIssue){status("in_review")}, []int{1}, nil, []watchWant{{watchPerson, watchRequestReview, 0}}},
		{"S1 the lead's own run failed", []func(*watchIssue){last(watchRun{Status: "failed", FailureReason: "timeout"})}, []int{1}, nil,
			[]watchWant{{watchStalled, watchRunFailedInfra, 0}}},
		{"work that waits for the request does not hide it", []func(*watchIssue){ended, queuedAfter(1)}, []int{1}, nil,
			[]watchWant{{watchStalled, watchRequestOpen, 0}, {watchBehind, "", 1}}},
		{"two requests, nothing else", []func(*watchIssue){ended, ended}, []int{1, 2}, nil,
			[]watchWant{{watchStalled, watchRequestOpen, 0}, {watchStalled, watchRequestOpen, 0}}},
		{"a member's issue with a running blocker", []func(*watchIssue){with(member, blocked(2)), running}, nil, nil, []watchWant{live, live}},
		{"work behind a member's issue", []func(*watchIssue){blocked(2), member}, nil, nil,
			[]watchWant{{watchBehind, "", 2}, {watchPerson, watchPersonAssigned, 0}}},
		{"only parked work", []func(*watchIssue){parked, parked}, nil, nil, []watchWant{{watchParked, "", 0}, {watchParked, "", 0}}},
		{"a parent with a running and a parked child", []func(*watchIssue){children(2, 3), running, parked}, nil, nil,
			[]watchWant{live, live, {watchParked, "", 0}}},
		{"S5 parked work someone waits for", []func(*watchIssue){queuedAfter(2), parked}, nil, nil,
			[]watchWant{{watchBehind, "", 2}, {watchStalled, watchHeadNotStarted, 0}}},
		{"parked work is wanted through a chain", []func(*watchIssue){queuedAfter(2), with(parked, func(i *watchIssue) { i.BlockedBy = wids(3) }), parked}, nil, nil,
			[]watchWant{{watchBehind, "", 3}, {watchBehind, "", 3}, {watchStalled, watchHeadNotStarted, 0}}},
		{"waits for another issue that runs", []func(*watchIssue){waitsOn(2), running}, nil, nil, []watchWant{live, live}},
		{"waits for another issue that stalled", []func(*watchIssue){waitsOn(2), ended}, nil, nil,
			[]watchWant{{watchBehind, "", 2}, {watchStalled, watchRunEndedOpen, 0}}},
		{"a stalled blocker counts even beside a running one", []func(*watchIssue){blocked(2, 3), running, ended}, nil, nil,
			[]watchWant{{watchBehind, "", 3}, live, {watchStalled, watchRunEndedOpen, 0}}},
		{"S6 two issues wait for each other", []func(*watchIssue){blocked(2), blocked(1), queuedAfter(2)}, nil, nil,
			[]watchWant{{watchStalled, watchWaitCycle, 0}, {watchBehind, "", 1}, {watchBehind, "", 1}}},
		{"S6 an issue waits for itself", []func(*watchIssue){waitsOn(1)}, nil, nil, []watchWant{{watchStalled, watchWaitCycle, 0}}},
		{"a blocker nobody watches", []func(*watchIssue){blocked(2), with(ended, func(i *watchIssue) { i.ProjectHeld = true })}, nil, []int{2},
			[]watchWant{held, {watchStalled, watchRunEndedOpen, 0}}},
		{"a blocker nobody watches that runs", []func(*watchIssue){blocked(2), with(running, func(i *watchIssue) { i.ProjectHeld = true })}, nil, []int{2}, []watchWant{live, live}},
		{"a blocker parked in another project", []func(*watchIssue){blocked(2), parked}, nil, []int{2},
			[]watchWant{held, {watchStalled, watchHeadNotStarted, 0}}},
		{"a stalled blocker the other project reports", []func(*watchIssue){blocked(2), ended}, nil, []int{2},
			[]watchWant{{watchBehind, "", 2}, {watchStalled, watchRunEndedOpen, 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := watchSnap(tc.issues...)
			for _, n := range tc.requests {
				snap.Requests[wid(n)] = true
			}
			for _, n := range tc.external {
				delete(snap.InProject, wid(n))
			}
			got := classifyProject(snap, watchNow)
			for i, want := range tc.want {
				r := got[wid(i+1)]
				if r.State != want.state || r.Kind != want.kind || (want.root != 0 && r.Root != wid(want.root)) {
					t.Errorf("issue %d: got %s/%s root %v, want %s/%s root %d", i+1, r.State, r.Kind, r.Root.Bytes[15], want.state, want.kind, want.root)
				}
			}
		})
	}
}

func TestClassifyReportsOneRootForAChain(t *testing.T) {
	issues := []func(*watchIssue){last(watchRun{Status: "failed", FailureReason: "agent_error"})}
	for n := 2; n <= 11; n++ {
		issues = append(issues, queuedAfter(n-1))
	}
	got := classifyProject(watchSnap(issues...), watchNow)
	if r := got[wid(1)]; r.State != watchStalled || r.Behind != 10 {
		t.Errorf("root = %s with %d behind, want stalled with 10", r.State, r.Behind)
	}
	for n := 2; n <= 11; n++ {
		if r := got[wid(n)]; r.State != watchBehind || r.Root != wid(1) {
			t.Errorf("issue %d = %s behind %d, want behind 1", n, r.State, r.Root.Bytes[15])
		}
	}
}

// Every open issue gets exactly one verdict, and a live one can always name what keeps
// it alive.
func TestClassifyRandomGraphs(t *testing.T) {
	for seed := int64(1); seed <= 5000; seed++ {
		rng := rand.New(rand.NewSource(seed))
		snap := randomWatchSnapshot(rng)
		got := classifyProject(snap, watchNow)
		if len(got) != len(snap.Issues) {
			t.Fatalf("seed %d: %d results for %d issues", seed, len(got), len(snap.Issues))
		}
		if err := checkWatchResults(snap, got); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}

func randomWatchSnapshot(rng *rand.Rand) watchSnapshot {
	n := 1 + rng.Intn(9)
	some := func(p float64) []pgtype.UUID {
		var out []pgtype.UUID
		for i := 1; i <= n; i++ {
			if rng.Float64() < p {
				out = append(out, wid(i))
			}
		}
		return out
	}
	statuses := []string{"running", "dispatched", "queued", "deferred", "waiting_local_directory"}
	ends := []string{"completed", "failed", "cancelled"}
	when := func() time.Time { return watchNow.Add(time.Duration(rng.Intn(200*60)-100*60) * time.Minute) }
	flip := func() bool { return rng.Intn(3) == 0 }
	edits := make([]func(*watchIssue), n)
	for i := range edits {
		edits[i] = func(w *watchIssue) {
			if flip() {
				parked(w)
				w.RunQueued = flip()
			}
			w.AssigneeType = []string{"agent", "squad", "member", ""}[rng.Intn(4)]
			w.RunnerUsable, w.RoomBusy, w.ProjectHeld = !flip(), w.RunQueued && flip(), flip()
			w.ProposalPending, w.AppActionPending = rng.Intn(9) == 0, rng.Intn(9) == 0
			if flip() {
				w.Active = []watchRun{{Status: statuses[rng.Intn(5)], CreatedAt: ago(time.Duration(rng.Intn(900)) * time.Minute), StartedAt: ago(time.Duration(rng.Intn(900)) * time.Minute),
					FireAt: when(), RuntimeOnline: flip(), AgentBusy: flip(), BudgetHeld: flip()}}
			}
			if flip() {
				w.Last = &watchRun{Status: ends[rng.Intn(3)], CompletedAt: ago(time.Hour), CancelledByPerson: flip()}
			}
			if rng.Intn(5) == 0 {
				w.Wakeups = []watchWakeup{{Timer: flip(), Enabled: flip(), NextFireAt: when(), ArmedAt: when(), ExpiresAt: when(), WakesOnTimeout: flip()}}
			}
			if rng.Intn(6) == 0 {
				w.Wakeups = append(w.Wakeups, watchWakeup{Enabled: true, WaitsOn: wid(1 + rng.Intn(n))})
			}
			w.BlockedBy, w.Children = some(0.12), some(0.08)
			if w.RunQueued {
				w.RunAfter = some(0.15)
			}
		}
	}
	snap := watchSnap(edits...)
	for id := range snap.Issues {
		if rng.Intn(5) == 0 {
			snap.Requests[id] = true
		} else if rng.Intn(6) == 0 {
			delete(snap.InProject, id)
		}
	}
	return snap
}

func checkWatchResults(snap watchSnapshot, got map[pgtype.UUID]watchResult) error {
	behind := map[pgtype.UUID]int{}
	for id, r := range got {
		n := id.Bytes[15]
		issue := snap.Issues[id]
		switch r.State {
		case watchStalled, watchPerson:
			if r.Kind == "" {
				return fmt.Errorf("issue %d is %s for no reason", n, r.State)
			}
		case watchBehind:
			if root := got[r.Root]; root.State != watchStalled && root.State != watchPerson {
				return fmt.Errorf("issue %d is behind %d, which is %q", n, r.Root.Bytes[15], root.State)
			}
			if snap.InProject[id] {
				behind[r.Root]++
			}
		case watchParked:
			if !issue.Backlog || issue.RunQueued || issue.Last != nil || len(issue.Active) > 0 {
				return fmt.Errorf("issue %d is parked but had work", n)
			}
		case watchLive:
			ok := len(issue.Active) > 0 || issue.RoomBusy
			for _, w := range issue.Wakeups {
				ok = ok || w.Enabled && !w.WaitsOn.Valid
			}
			for _, ids := range [][]pgtype.UUID{issue.BlockedBy, issue.RunAfter, issue.Children} {
				for _, dep := range ids {
					ok = ok || got[dep].State == watchLive
				}
			}
			for _, w := range issue.Wakeups {
				ok = ok || got[w.WaitsOn].State == watchLive
			}
			if snap.Requests[id] {
				for other, o := range got {
					ok = ok || other != id && o.State == watchLive
				}
			}
			if !ok {
				return fmt.Errorf("issue %d is live and nothing keeps it alive", n)
			}
		default:
			return fmt.Errorf("issue %d has state %q", n, r.State)
		}
	}
	for id, r := range got {
		if r.Behind != behind[id] {
			return fmt.Errorf("issue %d has %d behind it, want %d", id.Bytes[15], r.Behind, behind[id])
		}
	}
	return nil
}
