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

// TestEvolutionStepsByProject: work steps are read per project, oldest project first, and the
// first-attempt pass rate counts the first step of each issue only. A step with no verdict is not
// counted as settled.
func TestEvolutionStepsByProject(t *testing.T) {
	o := newOutcomeFixture(t)
	shop := o.wsfx.Project(t, "Shop")
	blog := o.wsfx.Project(t, "Blog")
	storyA := o.wsfx.Issue(t, "story A", testutil.Cols{"status": "done"})
	storyB := o.wsfx.Issue(t, "story B", testutil.Cols{"status": "done"})
	storyC := o.wsfx.Issue(t, "story C", testutil.Cols{"status": "done"})
	storyD := o.wsfx.Issue(t, "story D", testutil.Cols{"status": "done"})
	storyE := o.wsfx.Issue(t, "story E", testutil.Cols{"status": "in_progress"})

	step := func(issue, project, verdict string, codes []string, minutesAgo int) {
		o.wsfx.Exec(t, `INSERT INTO work_step (id, workspace_id, issue_id, task_id, agent_id, project_id, stage, kind, verdict, reason_codes, tokens_in, tokens_out, completed_at)
			VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), $3, $4, 'developer', 'work', $5, $6, 100, 50, now() - ($7 * interval '1 minute'))`,
			o.fx.ID, issue, o.doer, project, verdict, codes, minutesAgo)
	}
	step(storyA, blog, "fail", []string{"missing_test"}, 100)
	step(storyA, blog, "pass", []string{}, 90)
	step(storyB, blog, "pass", []string{}, 80)
	step(storyC, shop, "partial", []string{"criteria_unmet", "missing_test"}, 60)
	step(storyD, shop, "pass", []string{}, 50)
	step(storyE, shop, "none", []string{}, 10)

	got := evolutionCall(t, o, o.doer)
	if got.Steps.Settled != 5 {
		t.Fatalf("settled = %d, want 5 (the unsettled step is not counted)", got.Steps.Settled)
	}
	if got.Steps.Status != "watch" || got.Steps.FirstPassRate == nil || *got.Steps.FirstPassRate != 0.5 {
		t.Fatalf("status %q first-pass %v, want watch at 0.5 (two of four first steps passed)", got.Steps.Status, got.Steps.FirstPassRate)
	}
	if len(got.Steps.Projects) != 2 || got.Steps.Projects[0].Title != "Blog" || got.Steps.Projects[1].Title != "Shop" {
		t.Fatalf("projects = %+v, want Blog then Shop", got.Steps.Projects)
	}
	if got.Steps.Projects[0].Settled != 3 || got.Steps.Projects[0].Fail != 1 || got.Steps.Projects[0].Pass != 2 {
		t.Fatalf("blog line = %+v, want three settled: one fail and two passes", got.Steps.Projects[0])
	}
	if len(got.Steps.TopCodes) == 0 || got.Steps.TopCodes[0] != (AgentEvolutionCode{Code: "missing_test", Count: 2}) {
		t.Fatalf("top codes = %+v, want missing_test twice first", got.Steps.TopCodes)
	}
}
