package handler

import (
	"net/http"
	"testing"

	"github.com/multica-ai/multica/server/internal/featureflags"
	"github.com/multica-ai/multica/server/internal/testutil"
)

// TestEnvelopeAgentForbidden: an agent acting through its own task may not set a squad's
// autonomy envelope (durable spec 3.4 and 3.5). The refusal is 403 and writes nothing.
func TestEnvelopeAgentForbidden(t *testing.T) {
	o := newOutcomeFixture(t)
	task := o.wsfx.Task(t, o.doer, testutil.Cols{"issue_id": o.issue, "status": "running", "runtime_id": o.runtime})
	squad := o.wsfx.Squad(t, "envelope squad", o.doer)
	o.wsfx.Cleanup(t, `DELETE FROM squad_autonomy_envelope WHERE squad_id = $1`, squad)

	body := map[string]any{"floor_level": 0, "ceiling_level": 2, "reason": "an agent sets its own room"}
	req := agentReq(t, o.fx.ID, o.fx.Owner, o.doer, task, http.MethodPut, "/api/squads/"+squad+"/autonomy/envelope", body)
	testutil.Call(t, testHandler.SetSquadEnvelope, testutil.WithURLParams(req, "id", squad)).Want(http.StatusForbidden)

	if n := o.wsfx.Count(t, `SELECT count(*) FROM squad_autonomy_envelope WHERE squad_id = $1`, squad); n != 0 {
		t.Fatalf("envelope rows after an agent's refused write = %d, want none", n)
	}
}

// envelopeBossSquad is a company workspace with one squad and the durable outcomes flag on.
// It returns the workspace, the fixture, the squad id and a PUT helper for a human actor.
func envelopeBossSquad(t *testing.T) (companyWorkspace, *testutil.Fixture, string, func(userID string, body any) *testutil.Response) {
	t.Helper()
	withFeatureFlag(t, testHandler, featureflags.DurableOutcomes, true)
	fx := newCompanyWorkspace(t)
	wsfx := testutil.New(testPool, fx.ID, fx.Owner)
	leader := wsfx.Agent(t, "envelope leader", "")
	squad := wsfx.Squad(t, "envelope boss squad", leader)
	wsfx.Cleanup(t, `DELETE FROM squad_autonomy_envelope WHERE squad_id = $1`, squad)
	put := func(userID string, body any) *testutil.Response {
		return testutil.Call(t, testHandler.SetSquadEnvelope,
			testutil.WithURLParams(companyReq(userID, fx.ID, http.MethodPut, "/api/squads/"+squad+"/autonomy/envelope", body), "id", squad))
	}
	return fx, wsfx, squad, put
}

// TestEnvelopeInvertedBoundsIsEnvelopeViolation: a boss's envelope whose floor is above its
// ceiling is a 400 that names envelope_violation, and writes no envelope row.
func TestEnvelopeInvertedBoundsIsEnvelopeViolation(t *testing.T) {
	fx, wsfx, squad, put := envelopeBossSquad(t)

	wantOutcomeCode(t, put(fx.Admin, map[string]any{"floor_level": 2, "ceiling_level": 1, "reason": "floor above ceiling"}),
		http.StatusBadRequest, "envelope_violation")

	if n := wsfx.Count(t, `SELECT count(*) FROM squad_autonomy_envelope WHERE squad_id = $1`, squad); n != 0 {
		t.Fatalf("envelope rows after a refused envelope = %d, want none", n)
	}
}

// TestEnvelopeMissingBoundIsNotViolation: a body without a ceiling is a plain 400. Its
// response carries no code, so a client does not read it as an envelope_violation.
func TestEnvelopeMissingBoundIsNotViolation(t *testing.T) {
	fx, _, _, put := envelopeBossSquad(t)

	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	put(fx.Admin, map[string]any{"floor_level": 1, "reason": "no ceiling given"}).Want(http.StatusBadRequest).JSON(&body)
	if body.Code != "" || body.Error == "" {
		t.Fatalf("malformed envelope body reply = %+v, want an error message and no code", body)
	}
}
