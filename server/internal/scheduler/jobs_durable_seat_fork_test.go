package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeSeatDossierCleaner struct {
	calls int
	filed int
	err   error
}

func (f *fakeSeatDossierCleaner) CleanupMonthly(context.Context) (int, error) {
	f.calls++
	return f.filed, f.err
}

// TestDurableSeatCleanupJobRunsDailyAndFilesMonthly: the seat cleanup job runs once a day,
// makes one CleanupMonthly call per run, and reports the cleanup issues that run filed (spec 9.2).
func TestDurableSeatCleanupJobRunsDailyAndFilesMonthly(t *testing.T) {
	cleaner := &fakeSeatDossierCleaner{filed: 2}
	spec := DurableSeatCleanupJob(cleaner)
	if spec.Name != "durable_seat_cleanup" {
		t.Fatalf("job name = %q", spec.Name)
	}
	if spec.Cadence != 24*time.Hour {
		t.Fatalf("cadence = %s, want 24h", spec.Cadence)
	}
	res, err := spec.Handler(context.Background(), HandlerInput{})
	if err != nil || cleaner.calls != 1 || res.RowsAffected != 2 {
		t.Fatalf("run: calls %d rows %d err %v, want 1 call and 2 rows", cleaner.calls, res.RowsAffected, err)
	}
}

// TestDurableSeatCleanupJobReturnsCleanerError: a failed cleanup is returned to the scheduler.
func TestDurableSeatCleanupJobReturnsCleanerError(t *testing.T) {
	boom := errors.New("file cleanup issue failed")
	cleaner := &fakeSeatDossierCleaner{err: boom}
	spec := DurableSeatCleanupJob(cleaner)
	if _, err := spec.Handler(context.Background(), HandlerInput{}); !errors.Is(err, boom) {
		t.Fatalf("handler err = %v, want %v", err, boom)
	}
}
