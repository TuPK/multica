package featureflags

import (
	"context"
	"testing"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

func TestProjectWatchFlagsDefaultOff(t *testing.T) {
	flags := featureflag.NewService(featureflag.NewStaticProvider())
	if ProjectWatchEnabled(context.Background(), flags) || ProjectWatchActEnabled(context.Background(), flags) {
		t.Fatal("the project watch is on by default")
	}
}

func TestProjectWatchActNeedsWatch(t *testing.T) {
	ctx := context.Background()
	flags := featureflag.NewService(featureflag.NewEnvProvider("FF_"))
	t.Setenv("FF_PROJECT_WATCH_ACT", "true")
	if ProjectWatchActEnabled(ctx, flags) {
		t.Fatal("project_watch_act works without project_watch")
	}
	t.Setenv("FF_PROJECT_WATCH", "true")
	if !ProjectWatchEnabled(ctx, flags) || !ProjectWatchActEnabled(ctx, flags) {
		t.Fatal("both flags are on, but the watch does not act")
	}
}
