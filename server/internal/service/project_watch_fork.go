package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

const (
	watchGrace         = 20 * time.Minute // from the last reason to stand still to a confirmed finding
	watchReopenWithin  = 24 * time.Hour
	watchDowntime      = 10 * time.Minute // a longer gap between two reads means the watch was off
	watchSettle        = 5 * time.Minute  // after a start, before the server acts
	watchTickBudget    = 10 * time.Second // the scheduler runs its jobs one after another
	watchProjectBudget = 5 * time.Second
	watchPageLimit     = 200
	watchKeepFindings  = 90 * 24 * time.Hour
	watchPurgeLimit    = 500
)

// The states of project_watch.state.
const (
	projectWatchHealthy       = "healthy"
	projectWatchWaitingPerson = "waiting_person"
	projectWatchStalled       = "stalled"
	ProjectWatchHeld          = "held"
	ProjectWatchFinished      = "finished"
)

// ProjectWatchService finds the work of every active project that nothing will move
// (docs/specs/project-watch). It reads the database only; it never starts an agent to look.
type ProjectWatchService struct {
	Tasks *TaskService
	Now   func() time.Time // nil: time.Now
	Limit int32            // projects per tick; 0: watchPageLimit

	mu       sync.Mutex
	lastRead time.Time // the last reading of any project
	upSince  time.Time // when readings began after the last downtime
	// How often a repair did not go through, by project and finding. It is lost with the
	// server, which only gives the repair some more tries.
	refused map[pgtype.UUID]map[pgtype.UUID]int
}

// resume returns since when the watch has read projects without a longer gap.
func (s *ProjectWatchService) resume(now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.lastRead) > watchDowntime {
		s.upSince = now.Truncate(time.Microsecond) // as precise as evaluated_at
	}
	return s.upSince
}

func (s *ProjectWatchService) markRead(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastRead = now
}

func (s *ProjectWatchService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// watchDetail is project_watch_finding.detail.
type watchDetail struct {
	State         watchState `json:"state"`
	Behind        int        `json:"behind,omitempty"`
	LastRunID     string     `json:"last_run_id,omitempty"`
	FailureReason string     `json:"failure_reason,omitempty"`
}

// Tick reads the projects that waited longest and returns how many it read. One project
// that fails does not stop the others.
func (s *ProjectWatchService) Tick(ctx context.Context) (int, error) {
	if !featureflags.ProjectWatchEnabled(ctx, s.Tasks.FeatureFlags) {
		return 0, nil
	}
	started := time.Now()
	limit := s.Limit
	if limit == 0 {
		limit = watchPageLimit
	}
	projects, err := s.Tasks.Queries.ListProjectsToWatch(ctx, db.ListProjectsToWatchParams{PageLimit: limit})
	if err != nil {
		return 0, fmt.Errorf("list projects to watch: %w", err)
	}
	read := 0
	for _, p := range projects {
		if ctx.Err() != nil || time.Since(started) > watchTickBudget {
			break
		}
		read++
		s.read(ctx, p)
	}
	if err := s.purge(ctx); err != nil {
		slog.Warn("project watch: purge failed", "error", err)
	}
	s.observe(ctx, time.Since(started))
	return read, ctx.Err()
}

// read reads one project and records a failure on it.
func (s *ProjectWatchService) read(ctx context.Context, p db.ListProjectsToWatchRow) {
	if err := s.evaluateAndAct(ctx, p); err != nil {
		slog.Warn("project watch: read failed", "project_id", util.UUIDToString(p.ID), "error", err)
		if err := s.Tasks.Queries.RecordProjectWatchError(ctx, db.RecordProjectWatchErrorParams{
			ProjectID: p.ID, WorkspaceID: p.WorkspaceID, LastError: err.Error(), EvaluatedAt: watchTime(s.now()),
		}); err != nil {
			slog.Warn("project watch: could not record the failure", "error", err)
		}
		s.reportFailing(ctx, p)
	}
}

func (s *ProjectWatchService) observe(ctx context.Context, took time.Duration) {
	if s.Tasks.Metrics == nil {
		return
	}
	s.Tasks.Metrics.ObserveProjectWatchTick(took)
	rows, err := s.Tasks.Queries.CountProjectWatchStates(ctx)
	if err != nil {
		slog.Warn("project watch: count states failed", "error", err)
		return
	}
	states := map[string]int64{}
	for _, r := range rows {
		states[r.State] = r.Projects
	}
	s.Tasks.Metrics.SetProjectWatchProjects(states)
}

func (s *ProjectWatchService) purge(ctx context.Context) error {
	_, err := s.Tasks.Queries.PurgeWatchFindings(ctx, db.PurgeWatchFindingsParams{
		ResolvedBefore: watchTime(s.now().Add(-watchKeepFindings)), PageLimit: watchPurgeLimit,
	})
	return err
}

// EvaluateProject reads one project now. A project that is not watched is left alone.
func (s *ProjectWatchService) EvaluateProject(ctx context.Context, projectID pgtype.UUID) error {
	rows, err := s.Tasks.Queries.ListProjectsToWatch(ctx, db.ListProjectsToWatchParams{OnlyID: projectID, PageLimit: 1})
	if err != nil {
		return fmt.Errorf("find the project to watch: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	return s.evaluateAndAct(ctx, rows[0])
}

// watchReading is what one reading of a project found.
type watchReading struct {
	watch   db.ProjectWatch
	snap    watchSnapshot
	results map[pgtype.UUID]watchResult
}

func (s *ProjectWatchService) evaluate(ctx context.Context, p db.ListProjectsToWatchRow, acting bool) (reading watchReading, err error) {
	ctx, cancel := context.WithTimeout(ctx, watchProjectBudget)
	defer cancel()
	tx, err := s.Tasks.TxStarter.Begin(ctx)
	if err != nil {
		return reading, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	q, now := db.New(tx), s.now()
	upSince := s.resume(now)

	watch := db.UpsertProjectWatchParams{ProjectID: p.ID, WorkspaceID: p.WorkspaceID, State: ProjectWatchFinished, EvaluatedAt: watchTime(now), Acting: acting}
	var changes watchChanges
	switch {
	case p.Paused:
		watch.State = ProjectWatchHeld
		if err := q.DeleteOpenWatchFindings(ctx, db.DeleteOpenWatchFindingsParams{ProjectID: p.ID, WorkspaceID: p.WorkspaceID}); err != nil {
			return reading, fmt.Errorf("clear findings: %w", err)
		}
	case !p.Active || !p.HasWork:
		if changes, err = s.record(ctx, q, p, watchSnapshot{}, nil, false, now); err != nil {
			return reading, err
		}
	default:
		previous, err := q.GetProjectWatch(ctx, db.GetProjectWatchParams{ProjectID: p.ID, WorkspaceID: p.WorkspaceID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return reading, fmt.Errorf("load the last reading: %w", err)
		}
		snap, err := loadWatchSnapshot(ctx, tx, p.WorkspaceID, p.ID, now)
		if err != nil {
			return reading, err
		}
		results := classifyProject(snap, now)
		reading.snap, reading.results = snap, results
		// With many projects a reading can be old because the others came first.
		wasDown := previous.EvaluatedAt.Valid && ProjectWatchStopped(previous, now) && watchLastRead(previous).Before(upSince)
		if changes, err = s.record(ctx, q, p, snap, results, wasDown, now); err != nil {
			return reading, err
		}
		if !watchMoves(snap, classifyProject(withoutWatchRuns(snap), now)) {
			watch.NoLiveSince = previous.NoLiveSince
			if !watch.NoLiveSince.Valid {
				watch.NoLiveSince = watchTime(now)
			}
		}
		watch.State = projectState(snap, results, changes.stalled, watch.NoLiveSince, now)
		if watch.State == ProjectWatchFinished {
			watch.NoLiveSince = pgtype.Timestamptz{}
		}
	}
	if reading.watch, err = q.UpsertProjectWatch(ctx, watch); err != nil {
		return reading, fmt.Errorf("save the reading: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return reading, fmt.Errorf("commit: %w", err)
	}
	s.markRead(now)
	for _, kind := range changes.confirmed {
		s.Tasks.Metrics.RecordProjectWatchConfirmed(kind)
	}
	for _, f := range changes.resolved {
		s.Tasks.Metrics.RecordProjectWatchResolved(f.Kind, now.Sub(f.ConfirmedAt.Time))
	}
	return reading, nil
}

type watchChanges struct {
	stalled   bool // a confirmed finding keeps the project from moving
	confirmed []string
	resolved  []db.ProjectWatchFinding
}

// record brings the open findings of a project in line with a reading of it.
func (s *ProjectWatchService) record(ctx context.Context, q *db.Queries, p db.ListProjectsToWatchRow, snap watchSnapshot, results map[pgtype.UUID]watchResult, wasDown bool, now time.Time) (watchChanges, error) {
	var out watchChanges
	open, err := q.ListOpenWatchFindings(ctx, db.ListOpenWatchFindingsParams{ProjectID: p.ID, WorkspaceID: p.WorkspaceID})
	if err != nil {
		return out, fmt.Errorf("load findings: %w", err)
	}
	found := map[pgtype.UUID]watchResult{}
	for id, r := range results {
		if r.Kind != "" && snap.InProject[id] {
			found[id] = r
		}
	}
	var gone []pgtype.UUID
	for _, f := range open {
		r, ok := found[f.IssueID]
		if !ok {
			gone = append(gone, f.ID)
			if f.ConfirmedAt.Valid {
				out.resolved = append(out.resolved, f)
			}
			continue
		}
		delete(found, f.IssueID)
		detail := watchDetailOf(r, snap.Issues[f.IssueID])
		var before watchDetail
		_ = json.Unmarshal(f.Detail, &before)
		next := db.UpdateWatchFindingParams{ID: f.ID, Kind: string(r.Kind), FirstSeenAt: f.FirstSeenAt, ConfirmedAt: f.ConfirmedAt}
		// The clock starts again when the work itself changed, for example when a long run
		// ended, and when the watch was off: overdue runs and wakeups need a moment to start.
		if before.State != detail.State || (wasDown && !f.ConfirmedAt.Valid) {
			next.FirstSeenAt, next.ConfirmedAt = watchTime(now), pgtype.Timestamptz{}
		}
		if !next.ConfirmedAt.Valid && now.Sub(next.FirstSeenAt.Time) >= watchGrace {
			next.ConfirmedAt = watchTime(now)
			out.confirmed = append(out.confirmed, next.Kind)
		}
		if next.ConfirmedAt.Valid && watchBlocksProject(r) {
			out.stalled = true
		}
		if detail == before && next.Kind == f.Kind && next.ConfirmedAt == f.ConfirmedAt && next.FirstSeenAt == f.FirstSeenAt {
			continue
		}
		next.Detail, _ = json.Marshal(detail)
		if err := q.UpdateWatchFinding(ctx, next); err != nil {
			return out, fmt.Errorf("update finding: %w", err)
		}
	}
	if len(gone) > 0 {
		if err := q.ResolveWatchFindings(ctx, db.ResolveWatchFindingsParams{Ids: gone, ResolvedAt: watchTime(now)}); err != nil {
			return out, fmt.Errorf("resolve findings: %w", err)
		}
	}
	for id, r := range found {
		detail, _ := json.Marshal(watchDetailOf(r, snap.Issues[id]))
		n, err := q.ReopenWatchFinding(ctx, db.ReopenWatchFindingParams{
			IssueID: id, ProjectID: p.ID, Kind: string(r.Kind), Detail: detail, FirstSeenAt: watchTime(now), ResolvedAfter: watchTime(now.Add(-watchReopenWithin)),
		})
		if err != nil {
			return out, fmt.Errorf("reopen finding: %w", err)
		}
		if n > 0 {
			continue
		}
		if err := q.InsertWatchFinding(ctx, db.InsertWatchFindingParams{
			ID: dbid.NewV7(), WorkspaceID: p.WorkspaceID, ProjectID: p.ID, IssueID: id, Kind: string(r.Kind), Detail: detail, FirstSeenAt: watchTime(now),
		}); err != nil {
			return out, fmt.Errorf("add finding: %w", err)
		}
	}
	return out, nil
}

func watchDetailOf(r watchResult, issue watchIssue) watchDetail {
	d := watchDetail{State: r.State, Behind: r.Behind}
	if issue.Last != nil {
		d.LastRunID, d.FailureReason = util.UUIDToString(issue.Last.ID), issue.Last.FailureReason
	}
	return d
}

// watchBlocksProject reports a finding that keeps work from going on, rather than one
// that waits for a decision or warns about work that goes on.
func watchBlocksProject(r watchResult) bool {
	switch r.Kind {
	case watchBudgetHold, watchRuntimeOffline, watchQueueNotClaimed:
		return true
	}
	return r.State == watchStalled
}

// watchMoves reports whether anything in the project is live, or whether nothing is left
// but parked work.
func watchMoves(snap watchSnapshot, results map[pgtype.UUID]watchResult) bool {
	parked := true
	for id := range snap.InProject {
		if results[id].State == watchLive {
			return true
		}
		parked = parked && results[id].State == watchParked
	}
	return parked
}

// withoutWatchRuns leaves out the runs the watch started: waking a lead is not progress.
func withoutWatchRuns(snap watchSnapshot) watchSnapshot {
	issues := maps.Clone(snap.Issues)
	for id, issue := range issues {
		var active []watchRun
		for _, r := range issue.Active {
			if !r.FromWatch {
				active = append(active, r)
			}
		}
		issue.Active = active
		issues[id] = issue
	}
	snap.Issues = issues
	return snap
}

func projectState(snap watchSnapshot, results map[pgtype.UUID]watchResult, stalled bool, noLiveSince pgtype.Timestamptz, now time.Time) string {
	if stalled {
		return projectWatchStalled
	}
	live, person, parked := false, false, true
	for id := range snap.InProject {
		r := results[id]
		live = live || r.State == watchLive
		person = person || r.State == watchPerson || (r.State == watchBehind && results[r.Root].State == watchPerson)
		parked = parked && r.State == watchParked
	}
	switch {
	case parked:
		return ProjectWatchFinished
	case live:
		return projectWatchHealthy
	case person:
		return projectWatchWaitingPerson
	case noLiveSince.Valid && now.Sub(noLiveSince.Time) >= watchGrace:
		// Everything waits for work in another project that does not move. That project
		// reports it.
		return projectWatchStalled
	}
	return projectWatchHealthy
}

func watchTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}

// ProjectWatchStopped reports that the watch has not read the project for a while, so its
// findings say nothing about now.
func ProjectWatchStopped(w db.ProjectWatch, now time.Time) bool {
	return now.Sub(watchLastRead(w)) > watchDowntime
}

// watchLastRead is about when the last reading succeeded: a failed one moves evaluated_at
// too, and so does one whose actions failed.
func watchLastRead(w db.ProjectWatch) time.Time {
	if w.ErrorSince.Valid {
		return w.ErrorSince.Time
	}
	return w.EvaluatedAt.Time
}
