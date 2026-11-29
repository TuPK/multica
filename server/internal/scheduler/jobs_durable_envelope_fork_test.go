package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeEnvelopeRunner struct {
	calls int
	moved int
	err   error
}

func (f *fakeEnvelopeRunner) Nightly(context.Context) (int, error) {
	f.calls++
	return f.moved, f.err
}

// TestDurableEnvelopeJobRunsNightlyOnce: the envelope job runs once a day, makes one Nightly
// call per run, and reports the squads that run moved (spec 3.4, 14.7).
func TestDurableEnvelopeJobRunsNightlyOnce(t *testing.T) {
	runner := &fakeEnvelopeRunner{moved: 3}
	spec := DurableEnvelopeJob(runner)
	if spec.Name != "durable_envelope" {
		t.Fatalf("job name = %q", spec.Name)
	}
	if spec.Cadence != 24*time.Hour {
		t.Fatalf("cadence = %s, want 24h", spec.Cadence)
	}
	res, err := spec.Handler(context.Background(), HandlerInput{})
	if err != nil || runner.calls != 1 || res.RowsAffected != 3 {
		t.Fatalf("run: calls %d rows %d err %v, want 1 call and 3 rows", runner.calls, res.RowsAffected, err)
	}
}

// TestDurableEnvelopeJobReturnsRunnerError: a failed nightly run is returned to the scheduler
// so its retry policy applies.
func TestDurableEnvelopeJobReturnsRunnerError(t *testing.T) {
	boom := errors.New("squad lock failed")
	runner := &fakeEnvelopeRunner{err: boom}
	spec := DurableEnvelopeJob(runner)
	if _, err := spec.Handler(context.Background(), HandlerInput{}); !errors.Is(err, boom) {
		t.Fatalf("handler err = %v, want %v", err, boom)
	}
}
