package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/issueworkflow"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// stopAtBlockedGate stops a Trade request at stop 1 from its docs gate, which a person cannot
// have passed: the agent blocked it, and the customs gate approved. It returns the gate tasks.
func stopAtBlockedGate(t *testing.T, f tradeFlowFixture, request db.Issue) map[string]string {
	t.Helper()
	gates := f.driveToGate(t, request)
	blockTask(t, gates["docs_gate"])
	finishTask(t, gates["customs_gate"], f.Agents.CustomsGate, "approved")
	if st := advance(t, request).State; st.Step != "blocked" || stopOf(st) != issueworkflow.Stop1 {
		t.Fatalf("step %q, stop %v; want blocked at stop 1", st.Step, st.Stop)
	}
	return gates
}

// A person who waives a blocked gate of a stopped request closes that gate as waived. The gate
// counts as passed, the step goes on, and the waived task is not opened again.
func TestWaiverPassesBlockedGateAndTheStepGoesOn(t *testing.T) {
	f := newRehearsalFixture(t)
	request := f.newRequest(t)
	c := newFlowCaller(t, f, request)
	gates := stopAtBlockedGate(t, f, request)

	var state IssueFlowStateResponse
	c.call("manager", testHandler.ResumeIssueFlow, "POST", "/resume", map[string]any{
		"waive_gates": []string{"docs_gate"}, "note": "The owner waives the docs check for this release.",
	}).Want(http.StatusOK).JSON(&state)

	if state.Step == "blocked" || stopOf(state) != issueworkflow.StopNone {
		t.Fatalf("after the waiver: step %q, stop %v; want the request moved on", state.Step, stopOf(state))
	}
	if status, _, _ := issueStatusAndAssignee(t, gates["docs_gate"]); status != "done" {
		t.Fatalf("the waived gate is %q, want done", status)
	}
	if outcome := issueOutcomeOf(t, gates["docs_gate"]); outcome != issueworkflow.OutcomeWaived {
		t.Fatalf("the waived gate's outcome is %q, want %q", outcome, issueworkflow.OutcomeWaived)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM activity_log WHERE issue_id = $1 AND action = 'flow_gate_waived'`, gates["docs_gate"]); n != 1 {
		t.Fatalf("flow_gate_waived entries = %d, want 1", n)
	}
	if got := tasksAt(t, request, "gate", 0); len(got) != 2 {
		t.Fatalf("gate tasks of round 0 = %v; a waived gate must not open a new round", got)
	}
}

// A waiver is a decision with a reason: without a note nothing is waived.
func TestWaiverNeedsANote(t *testing.T) {
	f := newRehearsalFixture(t)
	request := f.newRequest(t)
	c := newFlowCaller(t, f, request)
	gates := stopAtBlockedGate(t, f, request)

	c.call("manager", testHandler.ResumeIssueFlow, "POST", "/resume", map[string]any{
		"waive_gates": []string{"docs_gate"},
	}).Want(http.StatusUnprocessableEntity)
	if status, _, _ := issueStatusAndAssignee(t, gates["docs_gate"]); status != "blocked" {
		t.Fatalf("the gate is %q after a refused waiver, want blocked", status)
	}
}

// Only a blocked gate of the stopped step can be waived: a gate that approved is not one.
func TestWaiverOnlyTakesABlockedGateOfTheStoppedStep(t *testing.T) {
	f := newRehearsalFixture(t)
	request := f.newRequest(t)
	c := newFlowCaller(t, f, request)
	gates := stopAtBlockedGate(t, f, request)

	c.call("manager", testHandler.ResumeIssueFlow, "POST", "/resume", map[string]any{
		"waive_gates": []string{"customs_gate"}, "note": "x",
	}).Want(http.StatusUnprocessableEntity)
	if outcome := issueOutcomeOf(t, gates["customs_gate"]); outcome == issueworkflow.OutcomeWaived {
		t.Fatalf("an approved gate was waived")
	}
}

// Waiving is for the members who manage the squad. A plain member cannot waive a gate.
func TestWaiverIsRefusedForAPlainMember(t *testing.T) {
	f := newRehearsalFixture(t)
	request := f.newRequest(t)
	c := newFlowCaller(t, f, request)
	gates := stopAtBlockedGate(t, f, request)

	c.call("plain", testHandler.ResumeIssueFlow, "POST", "/resume", map[string]any{
		"waive_gates": []string{"docs_gate"}, "note": "x",
	}).Want(http.StatusForbidden)
	if status, _, _ := issueStatusAndAssignee(t, gates["docs_gate"]); status != "blocked" {
		t.Fatalf("the gate is %q after a refused waiver, want blocked", status)
	}
}

// issueOutcomeOf is the outcome an issue reported ("" when none).
func issueOutcomeOf(t *testing.T, issueID string) string {
	t.Helper()
	var outcome *string
	dbfx.QueryRow(t, `SELECT outcome FROM issue WHERE id = $1`, issueID).Scan(&outcome)
	if outcome == nil {
		return ""
	}
	return *outcome
}
