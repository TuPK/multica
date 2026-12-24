package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

const (
	stalledWatchPrefix    = "watch:"
	stalledRemindInterval = 6 * time.Hour
	stalledReminders      = 2 // after the first wake
)

// watchProcessStart is when this server started. Tests move it.
var watchProcessStart = time.Now()

// stalledFromWatch answers a stalled condition from the findings of the project watch.
// handled is false when the watch does not cover the project, so the rule looks itself.
func (s *IssueWakeupService) stalledFromWatch(ctx context.Context, tx pgx.Tx, w db.IssueWakeup, idleMinutes int) (met bool, fingerprint string, observed map[string]any, handled bool, err error) {
	if !featureflags.ProjectWatchEnabled(ctx, s.Tasks.FeatureFlags) {
		return false, "", nil, false, nil
	}
	q, now := db.New(tx), time.Now()
	issue, err := q.GetIssue(ctx, w.IssueID)
	if err != nil {
		return false, "", nil, false, err
	}
	watch, err := q.GetProjectWatch(ctx, db.GetProjectWatchParams{ProjectID: issue.ProjectID, WorkspaceID: w.WorkspaceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil, false, nil
	}
	if err != nil {
		return false, "", nil, false, err
	}
	if ProjectWatchStopped(watch, now) {
		if now.Sub(watchProcessStart) <= watchDowntime {
			// The server just came back. The first reading is due within minutes, and what
			// was overdue needs a moment to start.
			return w.ConditionState != "", w.ConditionState, nil, true, nil
		}
		return false, "", nil, false, nil
	}
	if featureflags.ProjectWatchActEnabled(ctx, s.Tasks.FeatureFlags) {
		return false, "", nil, true, nil // the server wakes the lead itself
	}
	findings, err := q.ListConfirmedWatchFindings(ctx, db.ListConfirmedWatchFindingsParams{ProjectID: issue.ProjectID, WorkspaceID: w.WorkspaceID})
	if err != nil {
		return false, "", nil, false, err
	}
	var keys []string
	stalled := []map[string]any{}
	var since time.Time
	for _, f := range findings {
		var detail watchDetail
		if err := json.Unmarshal(f.Detail, &detail); err != nil {
			return false, "", nil, false, err
		}
		idle := now.Sub(f.FirstSeenAt.Time)
		if detail.State != watchStalled || idle < time.Duration(idleMinutes)*time.Minute {
			continue
		}
		if since.IsZero() || f.ConfirmedAt.Time.Before(since) {
			since = f.ConfirmedAt.Time
		}
		keys = append(keys, util.UUIDToString(f.IssueID))
		if len(stalled) < stalledObservationMax {
			stalled = append(stalled, map[string]any{
				"identifier": f.IssuePrefix + "-" + strconv.Itoa(int(f.Number)), "status": f.Status, "idle_minutes": int(idle.Minutes()),
				"reason": f.Kind, "behind": detail.Behind,
			})
		}
	}
	if len(keys) == 0 {
		return false, "", nil, true, nil
	}
	total := len(keys)
	slices.Sort(keys)
	// One more key for every reminder that is due.
	for n := 1; n <= min(stalledReminders, int(now.Sub(since)/stalledRemindInterval)); n++ {
		keys = append(keys, "#"+strconv.Itoa(n))
	}
	return true, stalledWatchPrefix + strings.Join(keys, ","), map[string]any{"stalled": stalled, "total": total}, true, nil
}

// stalledWatchNews reports whether an issue stands still that the rule has not woken its
// agent for, or a reminder is due. An issue that moves again is no reason to wake it.
// A state without the prefix comes from the rule's own query, which holds the same ids.
func stalledWatchNews(previous, current string) bool {
	seen := strings.Split(strings.TrimPrefix(previous, stalledWatchPrefix), ",")
	for _, key := range strings.Split(strings.TrimPrefix(current, stalledWatchPrefix), ",") {
		if !slices.Contains(seen, key) {
			return true
		}
	}
	return false
}
