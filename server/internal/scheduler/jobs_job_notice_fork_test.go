package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeJobNoticeDeliverer struct {
	calls int
	err   error
}

func (f *fakeJobNoticeDeliverer) Deliver(context.Context) error {
	f.calls++
	return f.err
}

func TestJobNoticeDispatchJobRunsEveryThirtySecondsAndIsValid(t *testing.T) {
	spec := JobNoticeDispatchJob(&fakeJobNoticeDeliverer{})
	if err := spec.validate(); err != nil {
		t.Fatalf("spec invalid: %v", err)
	}
	if spec.Name != JobNameJobNoticeDispatch || spec.Cadence != 30*time.Second {
		t.Fatalf("name/cadence = %q/%s, want %q every 30s", spec.Name, spec.Cadence, JobNameJobNoticeDispatch)
	}
	if spec.MaxAttempts != 1 {
		t.Errorf("MaxAttempts = %d; retries belong to the delivery rows, not the job", spec.MaxAttempts)
	}
}

func TestJobNoticeDispatchJobRunsTheDelivererAndReturnsItsError(t *testing.T) {
	d := &fakeJobNoticeDeliverer{}
	if _, err := JobNoticeDispatchJob(d).Handler(context.Background(), HandlerInput{}); err != nil || d.calls != 1 {
		t.Fatalf("handler error = %v after %d calls, want none and one", err, d.calls)
	}
	boom := errors.New("database unavailable")
	_, err := JobNoticeDispatchJob(&fakeJobNoticeDeliverer{err: boom}).Handler(context.Background(), HandlerInput{})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want the deliverer's error", err)
	}
}
