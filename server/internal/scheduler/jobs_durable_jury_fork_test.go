package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeJuryTimer struct {
	calls int
	err   error
}

func (f *fakeJuryTimer) Timeout(context.Context) error {
	f.calls++
	return f.err
}

// TestDurableJuryTimeoutJobRunsHourly: the jury job runs once an hour and makes one Timeout
// call per run (spec 8.3).
func TestDurableJuryTimeoutJobRunsHourly(t *testing.T) {
	timer := &fakeJuryTimer{}
	spec := DurableJuryTimeoutJob(timer)
	if spec.Name != "durable_jury_timeout" {
		t.Fatalf("job name = %q", spec.Name)
	}
	if spec.Cadence != time.Hour {
		t.Fatalf("cadence = %s, want 1h", spec.Cadence)
	}
	if _, err := spec.Handler(context.Background(), HandlerInput{}); err != nil || timer.calls != 1 {
		t.Fatalf("run: calls %d err %v, want 1 call and no error", timer.calls, err)
	}
}

// TestDurableJuryTimeoutJobReturnsTimerError: a timeout error is returned to the scheduler.
func TestDurableJuryTimeoutJobReturnsTimerError(t *testing.T) {
	boom := errors.New("panel row locked")
	timer := &fakeJuryTimer{err: boom}
	spec := DurableJuryTimeoutJob(timer)
	if _, err := spec.Handler(context.Background(), HandlerInput{}); !errors.Is(err, boom) {
		t.Fatalf("handler err = %v, want %v", err, boom)
	}
}
