package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// TestStepGateOnlyFromAnAgentsOwnRun: a member is refused; an agent is refused for a run that is
// not its own; an invalid code is a 400; the agent's own run records the gate once.
func TestStepGateOnlyFromAnAgentsOwnRun(t *testing.T) {
	o := newOutcomeFixture(t)
	own := o.wsfx.Task(t, o.verifier, testutil.Cols{"issue_id": o.issue, "status": "running", "runtime_id": o.runtime})
	other := o.wsfx.Task(t, o.doer, testutil.Cols{"issue_id": o.issue, "status": "running", "runtime_id": o.runtime})
	const path = "/api/steps/verdict"
	fail := map[string]any{"result": "fail", "reason_codes": []string{"missing_test"}, "note": "no test for the header"}

	req := companyReq(o.fx.Member, o.fx.ID, http.MethodPost, path, fail)
	wantOutcomeCode(t, testutil.Call(t, testHandler.RecordStepGate, req), http.StatusForbidden, "not_gate_run")

	req = agentReq(t, o.fx.ID, o.fx.Owner, o.verifier, other, http.MethodPost, path, fail)
	wantOutcomeCode(t, testutil.Call(t, testHandler.RecordStepGate, req), http.StatusForbidden, "not_gate_run")

	bad := map[string]any{"result": "fail", "reason_codes": []string{"not_a_code"}}
	req = agentReq(t, o.fx.ID, o.fx.Owner, o.verifier, own, http.MethodPost, path, bad)
	wantOutcomeCode(t, testutil.Call(t, testHandler.RecordStepGate, req), http.StatusBadRequest, "gate_invalid")

	req = agentReq(t, o.fx.ID, o.fx.Owner, o.verifier, own, http.MethodPost, path, fail)
	var out GateResponse
	testutil.Call(t, testHandler.RecordStepGate, req).Want(http.StatusOK).JSON(&out)
	if out.Result != "fail" || len(out.ReasonCodes) != 1 || out.ReasonCodes[0] != "missing_test" {
		t.Fatalf("gate = %+v, want fail with missing_test", out)
	}
	if n := o.wsfx.Count(t, `SELECT count(*) FROM work_gate WHERE task_id = $1`, own); n != 1 {
		t.Fatalf("gate rows for the run = %d, want 1", n)
	}
}
