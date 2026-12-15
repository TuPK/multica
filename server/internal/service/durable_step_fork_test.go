package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/jackc/pgx/v5/pgtype"
)

// stepFixtureTask makes one completed task for agentName on a new issue and returns the task
// id. The ingest cursor for these tests starts a few minutes before the task finished, so a
// run reads the task and never depends on the rows other tests leave behind.
func stepFixtureTask(t *testing.T, f principalFixture, agentName string, over testutil.Cols) (task string, from pgtype.Timestamptz) {
	t.Helper()
	agent := f.Agent(t, agentName, "")
	issue := f.Issue(t, "step ingest", testutil.Cols{})
	finished := time.Now().UTC().Add(-5 * time.Minute)
	cols := testutil.Cols{
		"issue_id":     issue,
		"status":       "completed",
		"completed_at": finished.Format(time.RFC3339),
	}
	for k, v := range over {
		cols[k] = v
	}
	task = f.Task(t, agent, cols)
	f.Cleanup(t, `DELETE FROM work_step WHERE task_id = $1`, task)
	return task, pgtype.Timestamptz{Time: finished.Add(-time.Minute), Valid: true}
}

// stepRow is the work_step row of one task as the tests read it.
type stepRow struct {
	Stage, Kind         string
	TokensIn, TokensOut int64
	Count               int
}

func stepRowOf(t *testing.T, f principalFixture, task string) stepRow {
	t.Helper()
	var r stepRow
	if err := f.Pool.QueryRow(context.Background(),
		`SELECT count(*)::int, coalesce(max(stage), ''), coalesce(max(kind), ''),
		        coalesce(sum(tokens_in), 0)::bigint, coalesce(sum(tokens_out), 0)::bigint
		   FROM work_step WHERE task_id = $1`, task,
	).Scan(&r.Count, &r.Stage, &r.Kind, &r.TokensIn, &r.TokensOut); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestIngestWritesOneStepPerCompletedTask(t *testing.T) {
	f, _ := companyWorkspace(t)
	task, from := stepFixtureTask(t, f, "SDLC Developer (SDLC_1)", testutil.Cols{})
	f.Insert(t, "task_usage", testutil.Cols{"task_id": task, "provider": "test", "model": "test-model", "input_tokens": 10, "output_tokens": 5})
	svc := &StepService{Queries: f.q}

	if _, _, _, err := svc.ingestPages(context.Background(), from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	got := stepRowOf(t, f, task)
	if got.Count != 1 {
		t.Fatalf("work_step rows for the task = %d, want 1", got.Count)
	}
	if got.Stage != "developer" || got.Kind != "work" {
		t.Fatalf("stage %q kind %q, want developer/work (suffix stripped from the squad copy name)", got.Stage, got.Kind)
	}
	if got.TokensIn != 10 || got.TokensOut != 5 {
		t.Fatalf("tokens in/out = %d/%d, want 10/5", got.TokensIn, got.TokensOut)
	}
}

func TestIngestIsIdempotent(t *testing.T) {
	f, _ := companyWorkspace(t)
	task, from := stepFixtureTask(t, f, "SDLC QA Tester", testutil.Cols{})
	svc := &StepService{Queries: f.q}
	ctx := context.Background()

	if _, _, _, err := svc.ingestPages(ctx, from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	// A second read from the same cursor, as after a restart, writes nothing for this task.
	if _, _, _, err := svc.ingestPages(ctx, from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	if got := stepRowOf(t, f, task); got.Count != 1 {
		t.Fatalf("work_step rows after a re-read = %d, want 1", got.Count)
	}
}

func TestIngestSkipsTasksThatDidNotComplete(t *testing.T) {
	f, _ := companyWorkspace(t)
	failed, from := stepFixtureTask(t, f, "SDLC Developer (SDLC_1)", testutil.Cols{"status": "failed"})
	cancelled, _ := stepFixtureTask(t, f, "SDLC Developer (SDLC_2)", testutil.Cols{"status": "cancelled"})
	svc := &StepService{Queries: f.q}

	if _, _, _, err := svc.ingestPages(context.Background(), from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	if got := stepRowOf(t, f, failed); got.Count != 0 {
		t.Fatalf("a failed task wrote %d steps, want 0", got.Count)
	}
	if got := stepRowOf(t, f, cancelled); got.Count != 0 {
		t.Fatalf("a cancelled task wrote %d steps, want 0", got.Count)
	}
}

func TestIngestTaskWithoutUsageHasZeroTokens(t *testing.T) {
	f, _ := companyWorkspace(t)
	task, from := stepFixtureTask(t, f, "SDLC Architect", testutil.Cols{})
	svc := &StepService{Queries: f.q}

	if _, _, _, err := svc.ingestPages(context.Background(), from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	got := stepRowOf(t, f, task)
	if got.Count != 1 || got.TokensIn != 0 || got.TokensOut != 0 {
		t.Fatalf("rows %d tokens %d/%d, want one row with zero tokens", got.Count, got.TokensIn, got.TokensOut)
	}
}

func TestIngestNonSquadAgentHasEmptyStage(t *testing.T) {
	f, _ := companyWorkspace(t)
	task, from := stepFixtureTask(t, f, "Research Lead", testutil.Cols{})
	svc := &StepService{Queries: f.q}

	if _, _, _, err := svc.ingestPages(context.Background(), from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	if got := stepRowOf(t, f, task); got.Count != 1 || got.Stage != "" {
		t.Fatalf("rows %d stage %q, want one row with an empty stage", got.Count, got.Stage)
	}
}

func TestIngestMarksVerificationRuns(t *testing.T) {
	f, _ := companyWorkspace(t)
	task, from := stepFixtureTask(t, f, "Secretary", testutil.Cols{
		"context": testutil.Raw(`'{"durable_kind":"verification"}'::jsonb`),
	})
	svc := &StepService{Queries: f.q}

	if _, _, _, err := svc.ingestPages(context.Background(), from, pgtype.UUID{}, stepIngestMaxPages); err != nil {
		t.Fatal(err)
	}
	if got := stepRowOf(t, f, task); got.Count != 1 || got.Kind != "verification" {
		t.Fatalf("rows %d kind %q, want one verification row", got.Count, got.Kind)
	}
}

func TestStageOfAgentStripsSquadCopySuffix(t *testing.T) {
	cases := map[string]string{
		"SDLC Developer":          "developer",
		"SDLC QA Tester (SDLC_3)": "qa",
		"SDLC DevOps (SDLC_1)":    "devops",
		"SDLC Developer (copy)":   "",
		"Growth Lab Checker":      "",
	}
	for name, want := range cases {
		if got := stageOfAgent(name); got != want {
			t.Errorf("stageOfAgent(%q) = %q, want %q", name, got, want)
		}
	}
}
