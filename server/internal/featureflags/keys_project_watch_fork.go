package featureflags

import (
	"context"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

// The project watch (docs/specs/project-watch). Both are off until an operator
// turns them on. ProjectWatch runs the job and records findings; ProjectWatchAct
// lets the server act on them. The clients read the watch from its own endpoint,
// so neither flag is published to them.
const (
	ProjectWatch    = "project_watch"
	ProjectWatchAct = "project_watch_act"
)

// ProjectWatchEnabled reports whether the server records findings.
func ProjectWatchEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ProjectWatch, false)
}

// ProjectWatchActEnabled reports whether the server acts on findings. It is off
// while the watch itself is off.
func ProjectWatchActEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return ProjectWatchEnabled(ctx, flags) && flags.IsEnabled(ctx, ProjectWatchAct, false)
}
