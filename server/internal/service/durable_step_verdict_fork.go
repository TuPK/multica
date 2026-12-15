package service

import (
	"slices"
	"time"
)

// Step verdicts (durable plan Phase 3, decision 5). A step's verdict is derived from the gate
// results of the reviewer and QA runs that came after it, and from the issue's transitions. It
// makes no call to an agent. The function is pure so the rules can be read and tested as a table.

// StepFact is one completed run on an issue, with the gate result it recorded, if any.
type StepFact struct {
	TaskID      string
	Stage       string // developer, fixer, reviewer, qa, or another stage; empty outside a squad
	Kind        string // work or verification
	CompletedAt time.Time
	Gate        string // pass, partial, fail, or empty when the run recorded no gate
	GateCodes   []string
}

// TransitionFact is one status change of the issue, oldest first.
type TransitionFact struct {
	From, To string
	At       time.Time
}

// StepVerdictInput is everything the rules read for one issue.
type StepVerdictInput struct {
	Steps       []StepFact
	Transitions []TransitionFact
}

// StepVerdict is the derived verdict of one step.
type StepVerdict struct {
	TaskID  string
	Verdict string // pass, partial, fail, or unverified; verification runs get none
	Codes   []string
}

// Status keys the rules read. A return is the issue going back from review to work.
const (
	stepStatusDone     = "done"
	stepStatusInReview = "in_review"
	stepStatusProgress = "in_progress"
	stepStatusBlocked  = "blocked"
)

// DeriveStepVerdicts returns one verdict per step, in the order the steps were given.
func DeriveStepVerdicts(in StepVerdictInput) []StepVerdict {
	reopens := reopenTimes(in.Transitions)
	returns := returnTimes(in.Transitions)
	done := isDoneNow(in.Transitions)
	out := make([]StepVerdict, 0, len(in.Steps))
	for _, s := range in.Steps {
		out = append(out, StepVerdict{TaskID: s.TaskID, Verdict: "none"})
		if s.Kind == "verification" {
			continue
		}
		v := &out[len(out)-1]
		gates := gatesAfter(in.Steps, s.CompletedAt)
		reopened := anyAfter(reopens, s.CompletedAt)
		switch s.Stage {
		case "developer", "fixer":
			failed, partial := gateOutcomes(gates)
			switch {
			case len(failed) > 0:
				v.Verdict, v.Codes = stepFail, unionCodes(failed)
			case anyAfter(returns, s.CompletedAt) || reopened:
				v.Verdict, v.Codes = stepFail, []string{"criteria_unmet"}
			case len(partial) > 0:
				v.Verdict, v.Codes = stepPartial, unionCodes(partial)
			case done:
				v.Verdict = stepPass
			default:
				v.Verdict = stepUnverified
			}
		case "reviewer":
			qaFailed, _ := gateOutcomes(gatesOfStage(gates, "qa"))
			switch {
			case reopened:
				v.Verdict, v.Codes = stepFail, []string{"criteria_unmet"}
			case len(qaFailed) > 0:
				v.Verdict, v.Codes = stepFail, unionCodes(qaFailed)
			case done:
				v.Verdict = stepPass
			default:
				v.Verdict = stepUnverified
			}
		case "qa":
			switch {
			case reopened:
				v.Verdict, v.Codes = stepFail, []string{"criteria_unmet"}
			case done:
				v.Verdict = stepPass
			default:
				v.Verdict = stepUnverified
			}
		default:
			switch {
			case reopened:
				v.Verdict, v.Codes = stepFail, []string{"criteria_unmet"}
			case done:
				v.Verdict = stepPass
			default:
				v.Verdict = stepUnverified
			}
		}
	}
	return out
}

const (
	stepPass       = "pass"
	stepFail       = "fail"
	stepPartial    = "partial"
	stepUnverified = "unverified"
)

// gatesAfter returns the gate-bearing steps that completed after at.
func gatesAfter(steps []StepFact, at time.Time) []StepFact {
	var out []StepFact
	for _, s := range steps {
		if s.Kind == "verification" || s.Gate == "" || !s.CompletedAt.After(at) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func gatesOfStage(gates []StepFact, stage string) []StepFact {
	var out []StepFact
	for _, g := range gates {
		if g.Stage == stage {
			out = append(out, g)
		}
	}
	return out
}

// gateOutcomes splits gates into the ones that failed and the ones that were partial.
func gateOutcomes(gates []StepFact) (failed, partial []StepFact) {
	for _, g := range gates {
		switch g.Gate {
		case "fail":
			failed = append(failed, g)
		case "partial":
			partial = append(partial, g)
		}
	}
	return failed, partial
}

// unionCodes returns the codes of the gates, once each, in the order they were given.
func unionCodes(gates []StepFact) []string {
	var codes []string
	for _, g := range gates {
		for _, c := range g.GateCodes {
			if !slices.Contains(codes, c) {
				codes = append(codes, c)
			}
		}
	}
	return codes
}

// reopenTimes are the moments the issue left done.
func reopenTimes(ts []TransitionFact) []time.Time {
	var out []time.Time
	for _, t := range ts {
		if t.From == stepStatusDone && t.To != stepStatusDone {
			out = append(out, t.At)
		}
	}
	return out
}

// returnTimes are the moments the issue went from review back to work.
func returnTimes(ts []TransitionFact) []time.Time {
	var out []time.Time
	for _, t := range ts {
		if t.From == stepStatusInReview && (t.To == stepStatusProgress || t.To == stepStatusBlocked) {
			out = append(out, t.At)
		}
	}
	return out
}

// isDoneNow reports whether the issue's last recorded status is done.
func isDoneNow(ts []TransitionFact) bool {
	return len(ts) > 0 && ts[len(ts)-1].To == stepStatusDone
}

func anyAfter(times []time.Time, at time.Time) bool {
	for _, t := range times {
		if t.After(at) {
			return true
		}
	}
	return false
}
