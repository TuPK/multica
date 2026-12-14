package service

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
)

// A paused project holds the runs its automation starts on its issues: a wakeup
// waits at its tick and its routine run stays queued at claim. A person's run is
// not held (see VerdictReasonProjectPaused).

func TestPausedProjectHoldsWakeupRuns(t *testing.T) {
	ctx := context.Background()
	f := newPrivateRunFixture(t, true)
	s := &IssueWakeupService{Tasks: f.svc.TaskSvc}
	w, err := s.Create(ctx, f.issue, parseTestUUID(t, f.member), pgtype.UUID{}, WakeupInput{
		AgentID: f.agent, Kind: "event", Mode: "continuous", EventTypes: []string{"comment.created"}, Instruction: "Review",
	})
	if err != nil {
		t.Fatal(err)
	}

	f.Exec(t, "UPDATE project SET status = 'paused' WHERE id = $1", f.project)
	f.Comment(t, util.UUIDToString(f.issue), "while paused")
	wakeDispatch(t, s, w)
	if n := wakeRuns(t, f.principalFixture, w.ID); n != 0 {
		t.Fatalf("wakeup runs while the project is paused = %d, want 0", n)
	}
	got, err := f.q.LocklessWakeup(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled {
		t.Fatal("a project pause disabled the wakeup rule; it should only hold its runs")
	}

	f.Exec(t, "UPDATE project SET status = 'in_progress' WHERE id = $1", f.project)
	wakeDispatch(t, s, w)
	if n := wakeRuns(t, f.principalFixture, w.ID); n != 1 {
		t.Fatalf("wakeup runs after the project starts again = %d, want 1", n)
	}
}

func TestPausedProjectClaimHoldsRoutineRunsOnly(t *testing.T) {
	ctx := context.Background()
	f := newPrivateRunFixture(t, true)
	f.Exec(t, "UPDATE project SET status = 'paused' WHERE id = $1", f.project)
	ws := parseTestUUID(t, f.WorkspaceID)
	runtime := f.Runtime(t, "pp-hold runtime", testutil.Cols{"owner_id": f.member})

	routine := f.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": runtime, "status": "queued", "originator_source": "trigger_owner", "originator_user_id": f.member, "accountable_user_id": f.member})
	// One pending task per issue and agent, so the human run is on a second issue of the paused project.
	other := f.Issue(t, "pp-hold second issue", testutil.Cols{"project_id": f.project, "creator_id": f.member})
	human := f.Task(t, f.agent, testutil.Cols{"issue_id": other, "runtime_id": runtime, "status": "queued", "originator_source": "direct_human", "originator_user_id": f.member, "accountable_user_id": f.member})
	for _, tc := range []struct {
		name   string
		id     string
		refuse bool
	}{
		{"routine run", routine, true},
		{"human run", human, false},
	} {
		task, err := f.q.GetAgentTask(ctx, parseTestUUID(t, tc.id))
		if err != nil {
			t.Fatal(err)
		}
		refusal, err := f.svc.TaskSvc.claimRefusalFor(ctx, f.q, ws, task)
		if err != nil {
			t.Fatalf("%s: claim gate: %v", tc.name, err)
		}
		if tc.refuse {
			if refusal == nil || refusal.Reason != VerdictReasonProjectPaused {
				t.Fatalf("%s: refusal = %+v, want %s", tc.name, refusal, VerdictReasonProjectPaused)
			}
		} else if refusal != nil {
			t.Fatalf("%s: refused with %q while the project is paused", tc.name, refusal.Reason)
		}
	}
}
