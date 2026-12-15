package service

import (
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

func verdictOf(t *testing.T, in StepVerdictInput, taskID string) StepVerdict {
	t.Helper()
	for _, v := range DeriveStepVerdicts(in) {
		if v.TaskID == taskID {
			return v
		}
	}
	t.Fatalf("no verdict for %s", taskID)
	return StepVerdict{}
}

// The table of the rules in durable plan decision 5. Each row is one story of an issue.
func TestDeriveStepVerdictsTable(t *testing.T) {
	dev := StepFact{TaskID: "dev", Stage: "developer", Kind: "work", CompletedAt: at(10)}
	rev := StepFact{TaskID: "rev", Stage: "reviewer", Kind: "work", CompletedAt: at(20)}
	qa := StepFact{TaskID: "qa", Stage: "qa", Kind: "work", CompletedAt: at(30)}
	done := TransitionFact{From: "in_progress", To: "done", At: at(40)}
	cases := []struct {
		name    string
		steps   []StepFact
		trans   []TransitionFact
		task    string
		verdict string
		codes   []string
	}{
		{
			name:    "reviewer rejects, QA passes later: developer still fails with the reviewer's codes",
			steps:   []StepFact{dev, {TaskID: "rev", Stage: "reviewer", Kind: "work", CompletedAt: at(20), Gate: "fail", GateCodes: []string{"missing_test"}}, {TaskID: "qa", Stage: "qa", Kind: "work", CompletedAt: at(30), Gate: "pass"}},
			trans:   []TransitionFact{done},
			task:    "dev",
			verdict: "fail",
			codes:   []string{"missing_test"},
		},
		{
			name:    "developer with a passing review and QA, done",
			steps:   []StepFact{dev, {TaskID: "rev", Stage: "reviewer", Kind: "work", CompletedAt: at(20), Gate: "pass"}, {TaskID: "qa", Stage: "qa", Kind: "work", CompletedAt: at(30), Gate: "pass"}},
			trans:   []TransitionFact{done},
			task:    "dev",
			verdict: "pass",
		},
		{
			name:    "single developer task, nothing after it, not done: unverified",
			steps:   []StepFact{dev},
			trans:   nil,
			task:    "dev",
			verdict: "unverified",
		},
		{
			name:    "returned from review to in_progress: developer fails with criteria_unmet",
			steps:   []StepFact{dev, rev},
			trans:   []TransitionFact{{From: "in_review", To: "in_progress", At: at(25)}, done},
			task:    "dev",
			verdict: "fail",
			codes:   []string{"criteria_unmet"},
		},
		{
			name:    "reopened twice: the latest state decides, and the reopen still fails the developer",
			steps:   []StepFact{dev, rev, qa},
			trans:   []TransitionFact{done, {From: "done", To: "in_progress", At: at(50)}, {From: "in_progress", To: "done", At: at(60)}, {From: "done", To: "todo", At: at(70)}},
			task:    "dev",
			verdict: "fail",
			codes:   []string{"criteria_unmet"},
		},
		{
			name:    "partial gate from QA gives the developer partial",
			steps:   []StepFact{dev, {TaskID: "qa", Stage: "qa", Kind: "work", CompletedAt: at(30), Gate: "partial", GateCodes: []string{"criteria_unmet"}}},
			trans:   []TransitionFact{done},
			task:    "dev",
			verdict: "partial",
			codes:   []string{"criteria_unmet"},
		},
		{
			name:    "reviewer approved and the issue stayed done: pass",
			steps:   []StepFact{rev, qa},
			trans:   []TransitionFact{done},
			task:    "rev",
			verdict: "pass",
		},
		{
			name:    "reviewer whose approval was reopened: fail",
			steps:   []StepFact{rev, qa},
			trans:   []TransitionFact{done, {From: "done", To: "in_progress", At: at(50)}},
			task:    "rev",
			verdict: "fail",
			codes:   []string{"criteria_unmet"},
		},
		{
			name:    "QA step, issue done and not reopened: pass",
			steps:   []StepFact{qa},
			trans:   []TransitionFact{done},
			task:    "qa",
			verdict: "pass",
		},
		{
			name:    "QA step, issue reopened after done: fail",
			steps:   []StepFact{qa},
			trans:   []TransitionFact{done, {From: "done", To: "todo", At: at(50)}},
			task:    "qa",
			verdict: "fail",
			codes:   []string{"criteria_unmet"},
		},
		{
			name:    "verification run gets no step verdict",
			steps:   []StepFact{{TaskID: "v", Stage: "", Kind: "verification", CompletedAt: at(5)}},
			trans:   []TransitionFact{done},
			task:    "v",
			verdict: "none",
		},
		{
			name:    "a stage outside the rules, issue done: pass",
			steps:   []StepFact{{TaskID: "sec", Stage: "security", Kind: "work", CompletedAt: at(15)}},
			trans:   []TransitionFact{done},
			task:    "sec",
			verdict: "pass",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := verdictOf(t, StepVerdictInput{Steps: c.steps, Transitions: c.trans}, c.task)
			if got.Verdict != c.verdict {
				t.Fatalf("verdict = %q, want %q", got.Verdict, c.verdict)
			}
			if !slices.Equal(got.Codes, c.codes) {
				t.Fatalf("codes = %v, want %v", got.Codes, c.codes)
			}
		})
	}
}
