package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/testutil"
)

// evolutionCall reads an agent's evolution through the handler, with the agent id in the route.
func evolutionCall(t *testing.T, o outcomeFixture, agentID string) AgentEvolutionResponse {
	t.Helper()
	req := companyReq(o.fx.Member, o.fx.ID, http.MethodGet, "/api/agents/"+agentID+"/evolution", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", agentID)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	var got AgentEvolutionResponse
	testutil.Call(t, testHandler.GetAgentEvolution, req).Want(http.StatusOK).JSON(&got)
	return got
}

// TestAgentEvolutionCountsSettledWork: a partial that settled this week is one settled work,
// one partial, a pass rate of one half, and one week and one project line.
func TestAgentEvolutionCountsSettledWork(t *testing.T) {
	o := newOutcomeFixture(t)
	o.wsfx.Exec(t, `UPDATE work_outcome SET verdict = 'partial', settled_at = now() WHERE id = $1`, o.outcome)

	got := evolutionCall(t, o, o.doer)
	if got.Totals.Settled != 1 || got.Totals.Partial != 1 {
		t.Fatalf("totals = %+v, want one settled partial", got.Totals)
	}
	if got.Totals.PassRate == nil || *got.Totals.PassRate != 0.5 {
		t.Fatalf("pass rate = %v, want 0.5", got.Totals.PassRate)
	}
	if len(got.Series) != 1 || got.Series[0].Settled != 1 {
		t.Fatalf("series = %+v, want one week with one settled outcome", got.Series)
	}
	if len(got.Projects) != 1 || got.Projects[0].ProjectID != nil {
		t.Fatalf("projects = %+v, want one line with no project", got.Projects)
	}
}

// TestAgentEvolutionIsEmptyBeforeAnythingSettles: an outcome that has not settled counts for
// nothing, and the pass rate is null rather than zero.
func TestAgentEvolutionIsEmptyBeforeAnythingSettles(t *testing.T) {
	o := newOutcomeFixture(t)
	o.wsfx.Exec(t, `UPDATE work_outcome SET settled_at = NULL WHERE id = $1`, o.outcome)

	got := evolutionCall(t, o, o.doer)
	if got.Totals.Settled != 0 || got.Totals.PassRate != nil {
		t.Fatalf("totals = %+v, want nothing settled and a null pass rate", got.Totals)
	}
	if len(got.Series) != 0 || len(got.Projects) != 0 {
		t.Fatalf("series %+v projects %+v, want both empty", got.Series, got.Projects)
	}
}
