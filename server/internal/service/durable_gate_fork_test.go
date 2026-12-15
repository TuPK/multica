package service

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// gateFixture is a run of one agent on one issue in the fixture's workspace. It returns the
// agent, the run and a StepService over the fixture.
func gateFixture(t *testing.T, f principalFixture) (agent, task string, svc *StepService) {
	t.Helper()
	agent = f.Agent(t, "SDLC Code Reviewer (SDLC_1)", "")
	issue := f.Issue(t, "gate issue", testutil.Cols{})
	runtime := f.Runtime(t, "gate runtime")
	task = f.Task(t, agent, testutil.Cols{"issue_id": issue, "status": "running", "runtime_id": runtime})
	f.Cleanup(t, `DELETE FROM work_gate WHERE task_id = $1`, task)
	return agent, task, &StepService{Queries: f.q}
}

func TestRecordGateRules(t *testing.T) {
	f, _ := companyWorkspace(t)
	agent, task, svc := gateFixture(t, f)
	ws := parseTestUUID(t, f.WorkspaceID)
	ag := parseTestUUID(t, agent)
	tk := parseTestUUID(t, task)
	ctx := context.Background()

	cases := []struct {
		name  string
		in    GateInput
		valid bool
	}{
		{"pass with no codes", GateInput{Result: "pass"}, true},
		{"pass with a code", GateInput{Result: "pass", ReasonCodes: []string{"regression"}}, false},
		{"fail with no code", GateInput{Result: "fail"}, false},
		{"partial with no code", GateInput{Result: "partial"}, false},
		{"unknown result", GateInput{Result: "unable"}, false},
		{"unknown code", GateInput{Result: "fail", ReasonCodes: []string{"nope"}}, false},
		{"code with case and spaces is normalised", GateInput{Result: "fail", ReasonCodes: []string{" Missing_Test "}}, true},
		{"too long a note", GateInput{Result: "pass", Note: strings.Repeat("x", gateNoteMax+1)}, false},
	}
	for _, c := range cases {
		_, err := svc.RecordGate(ctx, ws, ag, tk, c.in)
		if c.valid && err != nil {
			t.Errorf("%s: %v, want accepted", c.name, err)
		}
		if !c.valid && err == nil {
			t.Errorf("%s: accepted, want refused", c.name)
		}
	}
}

// TestRecordGateNormalisesCodes: the stored codes are lower-case and unique.
func TestRecordGateNormalisesCodes(t *testing.T) {
	f, _ := companyWorkspace(t)
	agent, task, svc := gateFixture(t, f)
	gate, err := svc.RecordGate(context.Background(), parseTestUUID(t, f.WorkspaceID), parseTestUUID(t, agent), parseTestUUID(t, task),
		GateInput{Result: "fail", ReasonCodes: []string{" Missing_Test ", "missing_test", "security"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gate.ReasonCodes, []string{"missing_test", "security"}) {
		t.Fatalf("codes = %v, want [missing_test security]", gate.ReasonCodes)
	}
}

// TestRecordGateRefusesAnotherAgentsRun: a run belongs to the agent that made it.
func TestRecordGateRefusesAnotherAgentsRun(t *testing.T) {
	f, _ := companyWorkspace(t)
	_, task, svc := gateFixture(t, f)
	stranger := f.Agent(t, "SDLC QA Tester (SDLC_2)", "")
	_, err := svc.RecordGate(context.Background(), parseTestUUID(t, f.WorkspaceID), parseTestUUID(t, stranger), parseTestUUID(t, task),
		GateInput{Result: "pass"})
	if err == nil {
		t.Fatal("gate recorded on another agent's run, want refused")
	}
}

// TestRecordGateUpdatesTheRunsOwnRow: a run that records again keeps one row, with the last result.
func TestRecordGateUpdatesTheRunsOwnRow(t *testing.T) {
	f, _ := companyWorkspace(t)
	agent, task, svc := gateFixture(t, f)
	ws, ag, tk := parseTestUUID(t, f.WorkspaceID), parseTestUUID(t, agent), parseTestUUID(t, task)
	ctx := context.Background()
	if _, err := svc.RecordGate(ctx, ws, ag, tk, GateInput{Result: "fail", ReasonCodes: []string{"build_break"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordGate(ctx, ws, ag, tk, GateInput{Result: "pass"}); err != nil {
		t.Fatal(err)
	}
	if n := f.Count(t, `SELECT count(*) FROM work_gate WHERE task_id = $1 AND result = 'pass'`, task); n != 1 {
		t.Fatalf("rows with the last result = %d, want 1", n)
	}
}

// TestReasonCodesMatchSkillText: the codes the platform accepts are the codes the review and QA
// skills tell their agents to use.
func TestReasonCodesMatchSkillText(t *testing.T) {
	for _, path := range []string{
		"../../../catalog/skills/builtin/sdlc-code-review/SKILL.md",
		"../../../catalog/skills/builtin/sdlc-qa-verification/SKILL.md",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var listed []string
		for _, line := range strings.Split(string(raw), "\n") {
			if rest, ok := strings.CutPrefix(line, "- The codes are: "); ok {
				list, _, _ := strings.Cut(rest, ".")
				for _, c := range strings.Split(list, ", ") {
					listed = append(listed, strings.TrimSpace(c))
				}
			}
		}
		if !slices.Equal(listed, GateReasonCodes()) {
			t.Errorf("%s lists codes %v, the platform accepts %v", path, listed, GateReasonCodes())
		}
	}
}
