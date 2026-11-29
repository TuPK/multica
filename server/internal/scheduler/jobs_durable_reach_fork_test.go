package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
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
