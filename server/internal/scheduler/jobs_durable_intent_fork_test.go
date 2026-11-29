package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeIntentExpirer struct {
	calls   int
	expired int
	err     error
}

func (f *fakeIntentExpirer) Expire(context.Context) (int, error) {
	f.calls++
	return f.expired, f.err
}

// TestDurableIntentExpiryJobRunsEveryMinute: the intent job runs every minute and makes one
// Expire call per run (spec 5.2).
func TestDurableIntentExpiryJobRunsEveryMinute(t *testing.T) {
	expirer := &fakeIntentExpirer{expired: 2}
	spec := DurableIntentExpiryJob(expirer)
	if spec.Name != "durable_intent_expiry" {
		t.Fatalf("job name = %q", spec.Name)
	}
	if spec.Cadence != time.Minute {
		t.Fatalf("cadence = %s, want 1m", spec.Cadence)
	}
	if _, err := spec.Handler(context.Background(), HandlerInput{}); err != nil || expirer.calls != 1 {
		t.Fatalf("run: calls %d err %v, want 1 call and no error", expirer.calls, err)
	}
}

// TestDurableIntentExpiryJobReturnsExpirerError: an expiry error is returned to the scheduler.
func TestDurableIntentExpiryJobReturnsExpirerError(t *testing.T) {
	boom := errors.New("intent row locked")
	expirer := &fakeIntentExpirer{err: boom}
	spec := DurableIntentExpiryJob(expirer)
	if _, err := spec.Handler(context.Background(), HandlerInput{}); !errors.Is(err, boom) {
		t.Fatalf("handler err = %v, want %v", err, boom)
	}
}
