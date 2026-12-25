package service

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
)

func planID(n byte) pgtype.UUID { return pgtype.UUID{Bytes: [16]byte{15: n}, Valid: true} }

// planCase is a project whose squad 9 has a lead that can run.
type planCase struct {
	in  watchPlanInput
	now time.Time
}

func newPlanCase() *planCase {
	now := time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
	return &planCase{now: now, in: watchPlanInput{
		ActSince: now.Add(-30 * 24 * time.Hour),
		Leads:    map[pgtype.UUID]watchLead{planID(9): {AgentID: planID(8), SquadID: planID(9), AnchorIssueID: planID(7), Runnable: true}},
	}}
}

// add puts in a finding that was confirmed a minute ago.
func (c *planCase) add(kind watchKind, change func(*watchFinding)) {
	f := watchFinding{ID: planID(byte(20 + len(c.in.Findings))), IssueID: planID(byte(40 + len(c.in.Findings))), SquadID: planID(9), Kind: kind,
		FirstSeen: c.now.Add(-21 * time.Minute), Confirmed: c.now.Add(-time.Minute), LastActivity: c.now.Add(-time.Hour), RuntimeOnline: true}
	if change != nil {
		change(&f)
	}
	c.in.Findings = append(c.in.Findings, f)
}

func (c *planCase) lead(change func(*watchLead)) {
	l := c.in.Leads[planID(9)]
	change(&l)
	c.in.Leads[planID(9)] = l
}

func (c *planCase) got() string {
	var out []string
	for _, a := range planWatchActions(c.in, c.now) {
		s := string(a.Kind)
		if a.Reason != "" {
			s += " " + a.Reason
		}
		out = append(out, fmt.Sprintf("%s x%d", s, len(a.Findings)))
	}
	return strings.Join(out, ", ")
}

func TestPlanWatchActions(t *testing.T) {
	ago := func(c *planCase, d time.Duration) time.Time { return c.now.Add(-d) }
	healed := func(n int, d time.Duration) func(*planCase) {
		return func(c *planCase) {
			c.add(watchRunFailedInfra, func(f *watchFinding) { f.HealCount, f.LastHeal = n, ago(c, d) })
		}
	}
	missed := func(rearmable bool, heals int, d time.Duration) func(*planCase) {
		return func(c *planCase) {
			c.add(watchReleaseMissed, func(f *watchFinding) {
				f.Rearmable, f.HealCount = rearmable, heals
				if heals > 0 {
					f.LastHeal = ago(c, d)
				} else {
					f.Confirmed = ago(c, d)
				}
			})
		}
	}
	woken := func(n int, d time.Duration) func(*planCase) {
		return func(c *planCase) {
			c.add(watchRunFailed, func(f *watchFinding) { f.LeadWakes, f.LastWake = n, ago(c, d) })
			c.lead(func(l *watchLead) { l.LastWake, l.WakesLastDay = ago(c, d), n })
		}
	}
	waits := func(kind watchKind, d time.Duration, reminded bool) func(*planCase) {
		return func(c *planCase) {
			c.add(kind, func(f *watchFinding) { f.FirstSeen, f.Reminded = ago(c, d), reminded })
		}
	}
	cases := []struct {
		name, want string
		setup      func(*planCase)
	}{
		{"nothing stands still", "", func(c *planCase) {}},
		{"infra failure, never retried", "retry x1", healed(0, 0)},
		{"infra failure, retried 59 minutes ago", "", healed(1, 59*time.Minute)},
		{"infra failure, retried 61 minutes ago", "retry x1", healed(1, 61*time.Minute)},
		{"infra failure, two retries", "wake_lead x1", healed(2, 2*time.Hour)},
		{"infra failure, machine gone", "notify person_needed x1", func(c *planCase) {
			c.add(watchRunFailedInfra, func(f *watchFinding) { f.RuntimeOnline = false })
		}},
		{"release missed", "rearm x1", missed(true, 0, time.Minute)},
		{"release repeated 4 minutes ago", "", missed(true, 1, 4*time.Minute)},
		{"release repeated 5 minutes ago", "wake_lead x1", missed(true, 1, 5*time.Minute)},
		{"release cannot be repeated, 4 minutes", "", missed(false, 0, 4*time.Minute)},
		{"release cannot be repeated, 5 minutes", "wake_lead x1", missed(false, 0, 5*time.Minute)},
		{"deferred and the quota is open again", "promote x1", func(c *planCase) {
			c.add(watchLongDeferral, func(f *watchFinding) { f.QuotaReopened = true })
		}},
		{"three issues of one squad", "wake_lead x3", func(c *planCase) {
			for range 3 {
				c.add(watchRunEndedOpen, nil)
			}
		}},
		{"the lead is on it", "", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.Pending = true })
		}},
		{"the lead ran 59 minutes ago", "", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.LastWake = ago(c, 59*time.Minute) })
		}},
		{"the lead ran 60 minutes ago", "wake_lead x1", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.LastWake = ago(c, 60*time.Minute) })
		}},
		{"woken 5 hours ago", "", woken(1, 5*time.Hour)},
		{"woken 6 hours ago", "wake_lead x1, notify lead_reminded x1", woken(1, 6*time.Hour)},
		{"woken three times", "notify lead_limit x1", woken(3, 6*time.Hour)},
		{"six runs of the lead today", "notify lead_limit x1", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.WakesLastDay, l.LastWake = 6, ago(c, 2*time.Hour) })
		}},
		{"the lead cannot run", "notify lead_blocked x1", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.Runnable = false })
		}},
		{"no lead", "notify no_lead x1", func(c *planCase) {
			c.add(watchRunFailed, func(f *watchFinding) { f.SquadID = pgtype.UUID{} })
		}},
		{"the lead's run has not begun for 119 minutes", "", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.Pending, l.PendingSince = true, ago(c, 119*time.Minute) })
		}},
		{"the lead's run has not begun for 2 hours", "notify lead_blocked x1", func(c *planCase) {
			c.add(watchRunFailed, nil)
			c.lead(func(l *watchLead) { l.Pending, l.PendingSince = true, ago(c, 2*time.Hour) })
		}},
		{"nothing moved for 1h59", "", func(c *planCase) { woken(1, 2*time.Hour)(c); c.in.NoLiveSince = ago(c, 119*time.Minute) }},
		{"nothing moved for 2h", "notify project_idle x1", func(c *planCase) { woken(1, 2*time.Hour)(c); c.in.NoLiveSince = ago(c, 2*time.Hour) }},
		{"everything waits for another project", "notify project_idle x0", func(c *planCase) { c.in.NoLiveSince = ago(c, 2*time.Hour) }},
		{"only a person's decision is open", "", func(c *planCase) {
			waits(watchProposalPending, 3*time.Hour, false)(c)
			c.in.NoLiveSince = ago(c, 3*time.Hour)
		}},
		{"quiet hours", "", func(c *planCase) { c.add(watchRunFailed, nil); c.in.QuietHours = true }},
		{"quiet hours, no lead", "notify no_lead x1", func(c *planCase) {
			c.add(watchRunFailed, func(f *watchFinding) { f.SquadID = pgtype.UUID{} })
			c.in.QuietHours = true
		}},
		{"a decision open for 23 hours", "", waits(watchProposalPending, 23*time.Hour, false)},
		{"a decision open for 25 hours", "notify person_wait x1", waits(watchProposalPending, 25*time.Hour, false)},
		{"a review open for 25 hours", "notify person_wait x1", waits(watchRequestReview, 25*time.Hour, false)},
		{"work nobody was given", "notify person_wait x1", waits(watchUnassigned, 25*time.Hour, false)},
		{"work nobody was given yet", "", waits(watchUnassigned, 23*time.Hour, false)},
		{"a person's own work", "", waits(watchPersonAssigned, 99*time.Hour, false)},
		{"a person's work that others wait for", "notify person_wait x1", waits(watchPersonAssigned, 25*time.Hour, true)},
		{"an app action has its own reminder", "", waits(watchAppActionPending, 99*time.Hour, true)},
		{"work left alone before actions were on", "notify dormant x2", func(c *planCase) {
			old := func(f *watchFinding) { f.LastActivity = c.in.ActSince.Add(-7*24*time.Hour - time.Minute) }
			c.add(watchRunFailedInfra, old)
			c.add(watchRunFailed, old)
			c.in.NoLiveSince = ago(c, 5*time.Hour)
		}},
		{"seven days is not old", "wake_lead x1", func(c *planCase) {
			c.add(watchRunFailed, func(f *watchFinding) { f.LastActivity = c.in.ActSince.Add(-7 * 24 * time.Hour) })
		}},
	}
	for _, kind := range []watchKind{watchLongDeferral, watchBudgetHold, watchRuntimeOffline, watchQueueNotClaimed, watchRunTooLong, watchChurn, watchWaitsOnHeldProject} {
		cases = append(cases, struct {
			name, want string
			setup      func(*planCase)
		}{string(kind), "notify person_needed x1", func(c *planCase) { c.add(kind, nil) }})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newPlanCase()
			tc.setup(c)
			if got := c.got(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A lead's run covers what is due. An issue it already runs for keeps its own clock.
func TestPlanWakesOnlyForWhatIsDue(t *testing.T) {
	c := newPlanCase()
	c.add(watchRunFailed, func(f *watchFinding) { f.LeadWakes, f.LastWake = 1, c.now.Add(-2*time.Hour) })
	c.add(watchRunFailed, nil)
	c.add(watchRunFailed, func(f *watchFinding) { f.LeadWakes, f.LastWake = 3, c.now.Add(-9*time.Hour) })
	for _, a := range planWatchActions(c.in, c.now) {
		if a.Kind == actWakeLead && !slices.Equal(a.Findings, []pgtype.UUID{c.in.Findings[1].ID}) {
			t.Errorf("woken for %v", a.Findings)
		}
	}
	if got := c.got(); got != "wake_lead x1, notify lead_limit x1" {
		t.Errorf("got %q", got)
	}
}

// remind runs the plan every hour and returns the hours a person was told.
func remind(c *planCase, hours int) []int {
	var at []int
	start := c.now
	for h := range hours + 1 {
		c.now = start.Add(time.Duration(h) * time.Hour)
		for _, a := range planWatchActions(c.in, c.now) {
			if a.Kind != actNotify {
				continue
			}
			at = append(at, h)
			if a.Fresh {
				c.in.NotifyCount = 0
			}
			c.in.NotifiedAt = c.now
			c.in.NotifyCount++
			for i := range c.in.Findings {
				if slices.Contains(a.Findings, c.in.Findings[i].ID) {
					c.in.Findings[i].Told = c.now
				}
			}
		}
	}
	return at
}

func days(n ...int) []int {
	for i := range n {
		n[i] *= 24
	}
	return n
}

func TestPlanReminders(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kind  watchKind
		setup func(*watchFinding)
		want  []int
	}{
		{"a stall", watchBudgetHold, nil, days(0, 1, 2, 3, 10, 17)},
		{"a decision", watchProposalPending, func(f *watchFinding) { f.FirstSeen = f.FirstSeen.Add(-24 * time.Hour) }, days(0, 3, 6, 9, 16)},
		{"old work", watchRunFailed, func(f *watchFinding) { f.LastActivity = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC) }, days(0, 7, 14)},
	} {
		c := newPlanCase()
		c.add(tc.kind, tc.setup)
		if got := remind(c, 17*24); !slices.Equal(got, tc.want) {
			t.Errorf("%s: told at hours %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A project whose reminders come once a week still reports a new stall at once.
func TestPlanTellsAboutANewStallAtOnce(t *testing.T) {
	c := newPlanCase()
	c.add(watchProposalPending, func(f *watchFinding) { f.FirstSeen, f.Told = c.now.Add(-60*24*time.Hour), c.now.Add(-2*time.Hour) })
	c.in.NotifiedAt, c.in.NotifyCount = c.now.Add(-2*time.Hour), 9
	if got := c.got(); got != "" {
		t.Fatalf("got %q, want no reminder yet", got)
	}
	c.add(watchRuntimeOffline, nil)
	if got := remind(c, 48); !slices.Equal(got, []int{0, 24, 48}) {
		t.Errorf("told at hours %v, want 0, 24 and 48", got)
	}

	// Several machines that drop out one by one are one notice an hour, not one each.
	c = newPlanCase()
	c.add(watchRuntimeOffline, func(f *watchFinding) { f.Told = c.now.Add(-59 * time.Minute) })
	c.add(watchRuntimeOffline, nil)
	c.in.NotifiedAt, c.in.NotifyCount = c.now.Add(-59*time.Minute), 1
	if got := c.got(); got != "" {
		t.Errorf("got %q 59 minutes after the last notice", got)
	}
}

func TestProjectWatchNextStep(t *testing.T) {
	for _, tc := range []struct {
		kind        watchKind
		heals, lead int32
		acting      bool
		want        string
	}{
		{watchRunFailedInfra, 0, 0, true, "platform"},
		{watchRunFailedInfra, 2, 0, true, "lead"},
		{watchRunFailedInfra, 0, 0, false, "lead"},
		{watchReleaseMissed, 0, 0, true, "platform"},
		{watchReleaseMissed, 1, 0, true, "lead"},
		{watchRunFailed, 0, 2, true, "lead"},
		{watchRunFailed, 0, 3, true, "person"},
		{watchRuntimeOffline, 0, 0, true, "person"},
		{watchProposalPending, 0, 0, false, "person"},
	} {
		got := ProjectWatchNextStep(db.ListConfirmedWatchFindingsRow{Kind: string(tc.kind), HealCount: tc.heals, LeadWakes: tc.lead}, tc.acting)
		if got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}
