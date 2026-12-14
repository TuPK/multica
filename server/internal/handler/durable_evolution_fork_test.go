package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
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
	if len(got.Works) != 1 || got.Works[0].Verdict != "partial" || got.Works[0].IssueTitle == "" {
		t.Fatalf("works = %+v, want the one settled partial with its issue title", got.Works)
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

// TestAgentEvolutionListsRepeatedFailures: a kind of failure that happened twice is listed once,
// with its count of two.
func TestAgentEvolutionListsRepeatedFailures(t *testing.T) {
	o := newOutcomeFixture(t)
	for range 2 {
		if _, err := testHandler.Queries.UpsertAgentLessonOccurrence(context.Background(), db.UpsertAgentLessonOccurrenceParams{
			ID:           dbid.NewV7(),
			WorkspaceID:  util.MustParseUUID(o.fx.ID),
			AgentID:      util.MustParseUUID(o.doer),
			PatternKey:   "evolution-test-" + o.doer,
			WorkClass:    "general",
			Verdict:      "fail",
			FailCause:    "criteria",
			FailedChecks: []string{"tests pass"},
			Title:        "Lesson: Write the spec",
			OutcomeID:    util.MustParseUUID(o.outcome),
		}); err != nil {
			t.Fatal(err)
		}
	}

	got := evolutionCall(t, o, o.doer)
	if len(got.Recurring) != 1 {
		t.Fatalf("recurring = %+v, want one kind of failure", got.Recurring)
	}
	if got.Recurring[0].Occurrences != 2 || len(got.Recurring[0].FailedChecks) != 1 {
		t.Fatalf("recurring[0] = %+v, want two occurrences and one failed check", got.Recurring[0])
	}
}
