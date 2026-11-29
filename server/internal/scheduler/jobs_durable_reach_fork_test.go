package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/featureflags"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

type fakeReachRunner struct {
	calls   int
	written int
	err     error
}

func (f *fakeReachRunner) Nightly(context.Context) (int, error) {
	f.calls++
	return f.written, f.err
}

// TestDurableReachJobWritesOneRunPerNight: the reach job runs once a day, makes one Nightly
// call per run, and reports how many workspaces that run wrote. The per-workspace loop lives
// in the runner, so the job never fans out across workspaces itself (spec 11.2, 14.7).
func TestDurableReachJobWritesOneRunPerNight(t *testing.T) {
	runner := &fakeReachRunner{written: 4}
	spec := DurableReachJob(runner)
	if spec.Name != "durable_reach" {
		t.Fatalf("job name = %q", spec.Name)
	}
	if spec.Cadence != 24*time.Hour {
		t.Fatalf("cadence = %s, want 24h", spec.Cadence)
	}
	res, err := spec.Handler(context.Background(), HandlerInput{})
	if err != nil || runner.calls != 1 || res.RowsAffected != 4 {
		t.Fatalf("run: calls %d rows %d err %v, want 1 call and 4 rows", runner.calls, res.RowsAffected, err)
	}
}

// TestDurableReachJobReturnsRunnerError: a failed nightly run is returned to the scheduler.
func TestDurableReachJobReturnsRunnerError(t *testing.T) {
	boom := errors.New("snapshot write failed")
	runner := &fakeReachRunner{err: boom}
	spec := DurableReachJob(runner)
	if _, err := spec.Handler(context.Background(), HandlerInput{}); !errors.Is(err, boom) {
		t.Fatalf("handler err = %v, want %v", err, boom)
	}
}

// TestDurableReachNightlyWritesEveryFixtureWorkspace runs the real reach runner over three fixture
// workspaces and checks that each one gets today's snapshot rows. The assertions read this test's
// own workspaces. The runner lists every workspace in the database, so its total is not asserted
// (spec 14.7). The runner pages through the workspaces; PageSize 2 makes the three fixtures cross
// a page boundary, so a run that stopped after the first page would miss one of them.
func TestDurableReachNightlyWritesEveryFixtureWorkspace(t *testing.T) {
	pool := integrationPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	day := now.Format("2006-01-02")

	owner := testutil.New(pool, "", "").User(t, "Reach Nightly Owner", testutil.UniqueEmail("reach-nightly-owner"))
	fx := testutil.New(pool, "", owner)

	var wsIDs []string
	for i := 0; i < 3; i++ {
		ws := fx.Workspace(t, "Reach nightly", "reach-nightly-"+uuid.NewString())
		fx.Cleanup(t, `DELETE FROM reach_snapshot WHERE workspace_id = $1`, ws)
		fx.Cleanup(t, `DELETE FROM effect_event WHERE workspace_id = $1`, ws)
		// One effect inside the window per workspace; Snapshot files a row only for a surface with activity.
		fx.Exec(t, `INSERT INTO effect_event (workspace_id, agent_id, source, target, effect_class, reversibility, decision, status, created_at)
			VALUES ($1, NULL, 'declared', 'https://example.com/nightly', 'write', 'reversible', 'allow', 'executed', $2)`,
			ws, now.AddDate(0, 0, -2))
		wsIDs = append(wsIDs, ws)
	}

	// durable_open depends on durable_effects and durable_outcomes (spec 14.1), so all three are on.
	p := featureflag.NewStaticProvider()
	for _, k := range []string{featureflags.DurableOpen, featureflags.DurableEffects, featureflags.DurableOutcomes} {
		p.Set(k, featureflag.Rule{Default: true})
	}
	reach := &service.ReachService{Queries: db.New(pool), Flags: featureflag.NewService(p), Now: func() time.Time { return now }, PageSize: 2}

	if _, err := DurableReachJob(reach).Handler(ctx, HandlerInput{}); err != nil {
		t.Fatalf("nightly run: %v", err)
	}

	for i, ws := range wsIDs {
		n := fx.Count(t, `SELECT COUNT(*) FROM reach_snapshot WHERE workspace_id = $1 AND snapshot_date = $2::date`, ws, day)
		if n < 1 {
			t.Errorf("fixture workspace %d: reach_snapshot rows for %s = %d, want at least 1", i, day, n)
		}
	}
}
