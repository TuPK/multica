package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/service"
)

type fakeProjectWatch int

func (f fakeProjectWatch) Tick(context.Context) (int, error) { return int(f), nil }

func TestProjectWatchJob(t *testing.T) {
	job := ProjectWatchJob(fakeProjectWatch(4))
	if job.Name != "project_watch" || job.Cadence != time.Minute || job.CatchUpMode != CatchUpLatestOnly || job.RunTimeout != 45*time.Second {
		t.Fatalf("job = %s every %s, catch up %v, timeout %s", job.Name, job.Cadence, job.CatchUpMode, job.RunTimeout)
	}
	if res, err := job.Handler(context.Background(), HandlerInput{}); err != nil || res.RowsAffected != 4 {
		t.Fatalf("handler = %d, %v; want 4", res.RowsAffected, err)
	}
	for _, watched := range service.WatchedJobs {
		if watched.Name == job.Name && watched.Cadence == job.Cadence {
			return
		}
	}
	t.Error("the health report does not watch the job")
}
