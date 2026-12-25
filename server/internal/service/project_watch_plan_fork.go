package service

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	watchMaxHeals       = 2 // reruns by the platform before a lead looks
	watchHealGap        = time.Hour
	watchMaxRefusals    = 10              // tries to repair a finding, a minute apart, before a lead or a person hears of it
	watchReleaseWait    = 5 * time.Minute // from a released wait to the run it starts
	watchMaxLeadWakes   = 3               // per finding
	watchMaxLeadPerDay  = 6               // per squad and project
	watchLeadGap        = time.Hour
	watchLeadRemind     = 6 * time.Hour
	watchLeadStartMax   = 2 * time.Hour // a lead run that has not begun by then will not
	watchIdleMax        = 2 * time.Hour
	watchPersonWaitMax  = 24 * time.Hour
	watchDormantBefore  = 7 * 24 * time.Hour
	watchNoticeGap      = time.Hour // stalls that appear one by one share a notice
	watchNoticeSoftGap  = 24 * time.Hour
	watchNoticeDaily    = 24 * time.Hour
	watchNoticePerson   = 3 * 24 * time.Hour
	watchNoticeWeekly   = 7 * 24 * time.Hour
	watchNoticeFrequent = 3 // reminders before they come once a week
)

type watchActionKind string

const (
	actRetry    watchActionKind = "retry"     // run failed work again
	actRearm    watchActionKind = "rearm"     // repeat the signal that the wait is over
	actPromote  watchActionKind = "promote"   // start a deferred run now
	actWakeLead watchActionKind = "wake_lead" // one run for everything the lead must look at
	actNotify   watchActionKind = "notify"
)

// The reasons of a notice, the first that holds is the one a person reads.
const (
	watchReasonLeadLimit    = "lead_limit"
	watchReasonNoLead       = "no_lead"
	watchReasonLeadBlocked  = "lead_blocked"
	watchReasonPersonNeeded = "person_needed"
	watchReasonProjectIdle  = "project_idle"
	watchReasonLeadReminded = "lead_reminded"
	watchReasonPersonWait   = "person_wait"
	watchReasonDormant      = "dormant"
)

var watchReasonOrder = []string{watchReasonLeadLimit, watchReasonNoLead, watchReasonLeadBlocked, watchReasonPersonNeeded,
	watchReasonProjectIdle, watchReasonLeadReminded, watchReasonPersonWait, watchReasonDormant}

// watchFinding is a confirmed finding with what decides its next step.
type watchFinding struct {
	ID, IssueID, SquadID                    pgtype.UUID // SquadID: whose lead answers for it
	Kind                                    watchKind
	Behind, HealCount, LeadWakes            int
	FirstSeen, Confirmed                    time.Time
	LastHeal, LastWake, LastActivity        time.Time
	Told                                    time.Time // when a notice last named it
	RuntimeOnline, QuotaReopened, Rearmable bool
	HealRefused                             bool // the last tries to repair it did not go through
	Reminded                                bool // other work waits for this person's issue, or it is the last one
}

type watchLead struct {
	AgentID, SquadID, AnchorIssueID pgtype.UUID // no AgentID: nobody leads this work
	Runnable                        bool
	Pending                         bool      // a run the watch started has not ended
	PendingSince                    time.Time // zero once that run began
	WakesLastDay                    int
	LastWake                        time.Time
}

type watchPlanInput struct {
	Findings                          []watchFinding
	Leads                             map[pgtype.UUID]watchLead // by watchFinding.SquadID
	NoLiveSince, ActSince, NotifiedAt time.Time
	NotifyCount                       int
	QuietHours                        bool
}

type watchAction struct {
	Kind     watchActionKind
	Findings []pgtype.UUID
	Lead     watchLead
	Reason   string
	Fresh    bool // the notice names something new, so its reminders start again
}

func watchKindWaitsForDecision(k watchKind) bool {
	switch k {
	case watchPersonAssigned, watchUnassigned, watchProposalPending, watchAppActionPending, watchRequestReview, watchCancelledByPerson:
		return true
	}
	return false
}

func watchKindNeedsPerson(k watchKind) bool {
	switch k {
	case watchBudgetHold, watchRuntimeOffline, watchRunTooLong, watchQueueNotClaimed, watchLongDeferral, watchChurn, watchWaitsOnHeldProject:
		return true
	}
	return false
}

// planWatchActions picks the cheapest step that can move each finding: the platform
// first, then one run of the lead, then a person. It returns at most one notice.
func planWatchActions(in watchPlanInput, now time.Time) []watchAction {
	p := watchPlanner{in: in, now: now, due: map[pgtype.UUID][]pgtype.UUID{}, reasons: map[string][]watchFinding{}}
	for _, f := range in.Findings {
		p.place(f)
	}
	for _, squad := range p.squads {
		p.actions = append(p.actions, watchAction{Kind: actWakeLead, Findings: p.due[squad], Lead: in.Leads[squad]})
	}
	if !in.NoLiveSince.IsZero() && now.Sub(in.NoLiveSince) >= watchIdleMax && (len(p.stuck) > 0 || len(in.Findings) == 0) {
		p.reasons[watchReasonProjectIdle] = p.stuck
	}
	return append(p.actions, p.notice()...)
}

type watchPlanner struct {
	in      watchPlanInput
	now     time.Time
	actions []watchAction
	squads  []pgtype.UUID // the squads whose lead is woken, in the order of the findings
	due     map[pgtype.UUID][]pgtype.UUID
	stuck   []watchFinding
	reasons map[string][]watchFinding
}

func (p *watchPlanner) tell(reason string, f watchFinding) {
	p.reasons[reason] = append(p.reasons[reason], f)
}

func (p *watchPlanner) heal(kind watchActionKind, f watchFinding) {
	p.actions = append(p.actions, watchAction{Kind: kind, Findings: []pgtype.UUID{f.ID}})
}

func (p *watchPlanner) place(f watchFinding) {
	switch {
	case p.in.ActSince.Sub(f.LastActivity) > watchDormantBefore:
		p.tell(watchReasonDormant, f)
		return
	case watchKindWaitsForDecision(f.Kind):
		// An app action reminds its approver by itself.
		if f.Kind != watchAppActionPending && (f.Kind != watchPersonAssigned || f.Reminded) && p.now.Sub(f.FirstSeen) >= watchPersonWaitMax {
			p.tell(watchReasonPersonWait, f)
		}
		return
	case f.Kind == watchLongDeferral && f.QuotaReopened && !f.HealRefused:
		p.heal(actPromote, f)
		return
	case watchKindNeedsPerson(f.Kind):
		p.tell(watchReasonPersonNeeded, f)
		return
	}
	p.stuck = append(p.stuck, f)
	switch f.Kind {
	case watchRunFailedInfra:
		switch {
		case !f.RuntimeOnline:
			p.tell(watchReasonPersonNeeded, f)
			return
		case f.HealCount < watchMaxHeals && !f.HealRefused:
			if f.HealCount == 0 || p.now.Sub(f.LastHeal) >= watchHealGap {
				p.heal(actRetry, f)
			}
			return
		}
	case watchReleaseMissed:
		since := f.Confirmed
		if f.HealCount > 0 {
			since = f.LastHeal
		} else if f.Rearmable && !f.HealRefused {
			p.heal(actRearm, f)
			return
		}
		if p.now.Sub(since) < watchReleaseWait {
			return
		}
	}
	p.lead(f)
}

func (p *watchPlanner) lead(f watchFinding) {
	lead := p.in.Leads[f.SquadID]
	due := f.LeadWakes == 0 || p.now.Sub(f.LastWake) >= watchLeadRemind
	if f.LeadWakes >= 2 || (f.LeadWakes == 1 && due) {
		p.tell(watchReasonLeadReminded, f)
	}
	switch {
	case !lead.AgentID.Valid:
		p.tell(watchReasonNoLead, f)
	case !lead.Runnable, !lead.PendingSince.IsZero() && p.now.Sub(lead.PendingSince) >= watchLeadStartMax:
		p.tell(watchReasonLeadBlocked, f)
	case lead.Pending:
	case f.LeadWakes >= watchMaxLeadWakes, due && lead.WakesLastDay >= watchMaxLeadPerDay:
		p.tell(watchReasonLeadLimit, f)
	case due && !p.in.QuietHours && p.now.Sub(lead.LastWake) >= watchLeadGap:
		if _, known := p.due[f.SquadID]; !known {
			p.squads = append(p.squads, f.SquadID)
		}
		p.due[f.SquadID] = append(p.due[f.SquadID], f.ID)
	}
}

// notice merges every reason into one message and decides whether it is time to send it.
func (p *watchPlanner) notice() []watchAction {
	a := watchAction{Kind: actNotify}
	seen, untold := map[pgtype.UUID]bool{}, map[bool]bool{} // by whether the reason is a mere wait
	for _, reason := range watchReasonOrder {
		findings, holds := p.reasons[reason]
		if !holds {
			continue
		}
		if a.Reason == "" {
			a.Reason = reason
		}
		soft := reason == watchReasonPersonWait || reason == watchReasonDormant
		for _, f := range findings {
			untold[soft] = untold[soft] || f.Told.IsZero()
			if !seen[f.ID] {
				seen[f.ID] = true
				a.Findings = append(a.Findings, f.ID)
			}
		}
	}
	if a.Reason == "" {
		return nil
	}
	since := p.now.Sub(p.in.NotifiedAt)
	every := watchNoticeDaily
	switch {
	case a.Reason == watchReasonDormant, p.in.NotifyCount > watchNoticeFrequent:
		every = watchNoticeWeekly
	case a.Reason == watchReasonPersonWait:
		every = watchNoticePerson
	}
	a.Fresh = (untold[false] && since >= watchNoticeGap) || (untold[true] && since >= watchNoticeSoftGap)
	if a.Fresh || p.in.NotifyCount == 0 || since >= every {
		return []watchAction{a}
	}
	return nil
}
