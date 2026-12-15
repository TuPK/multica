package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/google/uuid"
)

// stampFixture is a done issue with a developer step, a reviewer step that failed the work with
// missing_test, and a QA step that passed. The step rows are written as the ingest pass would write
// them. It returns the fixture, the issue and the three agents.
func stampFixture(t *testing.T, flagOn bool) (f principalFixture, issue string, svc *OutcomeService, dev, rev, qa string, tasks [3]string) {
	t.Helper()
	var vs *VerificationService
	f, issue, vs = batchChecksFixture(t, flagOn)
	svc = &OutcomeService{Queries: f.q, TxStarter: f.Pool, Flags: vs.Flags}
	dev = f.Agent(t, "SDLC Developer (SDLC_1)", "")
	rev = f.Agent(t, "SDLC Code Reviewer (SDLC_1)", "")
	qa = f.Agent(t, "SDLC QA Tester (SDLC_1)", "")
	f.Cleanup(t, `DELETE FROM agent_lesson WHERE agent_id IN ($1, $2, $3)`, dev, rev, qa)

	now := time.Now().UTC()
	steps := []struct {
		agent, stage string
		at           time.Time
		gate, codes  string
	}{
		{dev, "developer", now.Add(-40 * time.Minute), "", ""},
		{rev, "reviewer", now.Add(-30 * time.Minute), "fail", "ARRAY['missing_test']::text[]"},
		{qa, "qa", now.Add(-20 * time.Minute), "pass", "'{}'::text[]"},
	}
	for i, st := range steps {
		task := uuid.NewString()
		tasks[i] = task
		f.Cleanup(t, `DELETE FROM work_step WHERE task_id = $1`, task)
		f.Insert(t, "work_step", testutil.Cols{
			"id": uuid.NewString(), "workspace_id": f.WorkspaceID, "issue_id": issue, "task_id": task,
			"agent_id": st.agent, "stage": st.stage, "kind": "work", "completed_at": st.at,
		})
		if st.gate != "" {
			f.Cleanup(t, `DELETE FROM work_gate WHERE task_id = $1`, task)
			f.Insert(t, "work_gate", testutil.Cols{
				"id": uuid.NewString(), "workspace_id": f.WorkspaceID, "issue_id": issue, "task_id": task,
				"agent_id": st.agent, "result": st.gate, "reason_codes": testutil.Raw(st.codes),
			})
		}
	}
	return f, issue, svc, dev, rev, qa, tasks
}

func settleNow(t *testing.T, f principalFixture, svc *OutcomeService, issue string) {
	t.Helper()
	f.Exec(t, `UPDATE work_outcome SET settle_at = now() - interval '1 hour' WHERE issue_id = $1`, issue)
	if _, err := svc.Settle(context.Background(), time.Now()); err != nil {
		t.Fatalf("settle: %v", err)
	}
}

// TestSettleStampsStepVerdicts: settling writes each work step's derived verdict, with the reason
// codes of the gate that failed the work. The flag does not change the stamping.
func TestSettleStampsStepVerdicts(t *testing.T) {
	for _, flagOn := range []bool{true, false} {
		f, issue, svc, _, _, _, tasks := stampFixture(t, flagOn)
		settleNow(t, f, svc, issue)
		want := []string{"fail", "pass", "pass"}
		for i, task := range tasks {
			var verdict string
			if err := f.Pool.QueryRow(context.Background(), `SELECT verdict FROM work_step WHERE task_id = $1`, task).Scan(&verdict); err != nil {
				t.Fatal(err)
			}
			if verdict != want[i] {
				t.Errorf("flag %v: step %d verdict = %q, want %q", flagOn, i, verdict, want[i])
			}
		}
		var codes []string
		if err := f.Pool.QueryRow(context.Background(), `SELECT reason_codes FROM work_step WHERE task_id = $1`, tasks[0]).Scan(&codes); err != nil {
			t.Fatal(err)
		}
		if len(codes) != 1 || codes[0] != "missing_test" {
			t.Errorf("flag %v: developer codes = %v, want [missing_test]", flagOn, codes)
		}
	}
}

// TestFailedDeveloperStepWritesOneLessonToDeveloper: with batch checks on, the developer's failed
// step gets one lesson, on the developer agent and not on the agent that moved the issue to done.
func TestFailedDeveloperStepWritesOneLessonToDeveloper(t *testing.T) {
	f, issue, svc, dev, rev, qa, _ := stampFixture(t, true)
	settleNow(t, f, svc, issue)
	if n := f.Count(t, `SELECT count(*) FROM agent_lesson WHERE agent_id = $1 AND work_class = 'step:developer'`, dev); n != 1 {
		t.Fatalf("developer lessons = %d, want 1", n)
	}
	if n := f.Count(t, `SELECT count(*) FROM agent_lesson WHERE agent_id IN ($1, $2)`, rev, qa); n != 0 {
		t.Fatalf("lessons on the passing reviewer and QA = %d, want 0", n)
	}
}

// TestStepLessonsStayOffWithTheFlag: with batch checks off, a failed step is stamped but writes no
// lesson.
func TestStepLessonsStayOffWithTheFlag(t *testing.T) {
	f, issue, svc, dev, _, _, _ := stampFixture(t, false)
	settleNow(t, f, svc, issue)
	if n := f.Count(t, `SELECT count(*) FROM agent_lesson WHERE agent_id = $1`, dev); n != 0 {
		t.Fatalf("lessons with the flag off = %d, want 0", n)
	}
}
