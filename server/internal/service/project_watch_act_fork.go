package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// evaluateAndAct reads a project and, when the server may act, takes the next step for
// what stands still. A failed action is a failure of the reading: nobody else would notice
// that the stall it is for goes on.
func (s *ProjectWatchService) evaluateAndAct(ctx context.Context, p db.ListProjectsToWatchRow) error {
	acting := featureflags.ProjectWatchActEnabled(ctx, s.Tasks.FeatureFlags)
	reading, err := s.evaluate(ctx, p, acting)
	if err != nil || !acting || !s.settled() {
		return err
	}
	if err := s.act(ctx, reading); err != nil {
		return fmt.Errorf("act: %w", err)
	}
	if reading.watch.ErrorSince.Valid {
		if err := s.Tasks.Queries.ClearProjectWatchError(ctx, p.ID); err != nil {
			return fmt.Errorf("clear the last failure: %w", err)
		}
	}
	return nil
}

// settled reports whether the server has run long enough to act. Until the runtimes have
// reported again they look offline, and overdue runs and wakeups may still start.
func (s *ProjectWatchService) settled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Sub(s.upSince) >= watchSettle
}

// repaired counts a repair that did not go through. A run that already waits in the queue
// of the issue, for example, turns every retry away without an error.
func (s *ProjectWatchService) repaired(project, finding pgtype.UUID, did bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if did {
		delete(s.refused[project], finding)
		return
	}
	if s.refused == nil {
		s.refused = map[pgtype.UUID]map[pgtype.UUID]int{}
	}
	if s.refused[project] == nil {
		s.refused[project] = map[pgtype.UUID]int{}
	}
	s.refused[project][finding]++
}

// refusals returns how often a repair of each open finding did not go through, and forgets
// the findings that are closed.
func (s *ProjectWatchService) refusals(project pgtype.UUID, open []db.ProjectWatchFinding) map[pgtype.UUID]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.refused[project], func(id pgtype.UUID, _ int) bool {
		return !slices.ContainsFunc(open, func(f db.ProjectWatchFinding) bool { return f.ID == id })
	})
	if len(s.refused[project]) == 0 {
		delete(s.refused, project)
	}
	return maps.Clone(s.refused[project])
}

func (s *ProjectWatchService) act(ctx context.Context, r watchReading) error {
	q, watch := s.Tasks.Queries, r.watch
	open, err := q.ListOpenWatchFindings(ctx, db.ListOpenWatchFindingsParams{ProjectID: watch.ProjectID, WorkspaceID: watch.WorkspaceID})
	if err != nil {
		return fmt.Errorf("load findings: %w", err)
	}
	refused := s.refusals(watch.ProjectID, open)
	if len(open) == 0 && !watch.NoLiveSince.Valid && watch.NotifyCount == 0 {
		return nil
	}
	project, err := q.GetProjectInWorkspace(ctx, db.GetProjectInWorkspaceParams{ID: watch.ProjectID, WorkspaceID: watch.WorkspaceID})
	if err != nil {
		return fmt.Errorf("load the project: %w", err)
	}
	if len(open) == 0 && !watch.NoLiveSince.Valid && !watchLeadAtWork(r.snap) {
		return s.clearNotice(ctx, project)
	}
	if watch.State == ProjectWatchHeld || watch.State == ProjectWatchFinished {
		return nil
	}
	input, findings, err := s.planInput(ctx, project, r, open)
	if err != nil {
		return err
	}
	for i, f := range input.Findings {
		input.Findings[i].HealRefused = refused[f.ID] >= watchMaxRefusals
	}
	var failed []error
	for _, action := range planWatchActions(input, s.now()) {
		did, err := s.take(ctx, project, action, findings)
		if action.Kind != actWakeLead && action.Kind != actNotify {
			s.repaired(project.ID, action.Findings[0], did)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", action.Kind, err)) // the others still count
			continue
		}
		if did {
			s.Tasks.Metrics.RecordProjectWatchAction(string(action.Kind), action.Reason)
		}
	}
	return errors.Join(failed...)
}

// watchLeadAtWork reports a run of the watch that has not ended. Whether it freed the
// project shows only afterwards.
func watchLeadAtWork(snap watchSnapshot) bool {
	for id := range snap.InProject {
		for _, run := range snap.Issues[id].Active {
			if run.FromWatch {
				return true
			}
		}
	}
	return false
}

func (s *ProjectWatchService) take(ctx context.Context, project db.Project, action watchAction, findings map[pgtype.UUID]db.ProjectWatchFinding) (bool, error) {
	switch action.Kind {
	case actWakeLead:
		return s.wakeLead(ctx, project, action)
	case actNotify:
		return s.notify(ctx, project, action)
	}
	f := findings[action.Findings[0]]
	switch action.Kind {
	case actRetry:
		return s.retryRun(ctx, f)
	case actRearm:
		return s.rearmRelease(ctx, f)
	case actPromote:
		return s.promoteDeferred(ctx, f)
	}
	return false, fmt.Errorf("unknown action %q", action.Kind)
}

// planInput gathers what decides the next step of every confirmed finding.
func (s *ProjectWatchService) planInput(ctx context.Context, project db.Project, r watchReading, open []db.ProjectWatchFinding) (watchPlanInput, map[pgtype.UUID]db.ProjectWatchFinding, error) {
	q, now := s.Tasks.Queries, s.now()
	in := watchPlanInput{NoLiveSince: r.watch.NoLiveSince.Time, ActSince: r.watch.ActSince.Time, NotifiedAt: r.watch.NotifiedAt.Time, NotifyCount: int(r.watch.NotifyCount)}
	verdict, err := CompanyVerdict(ctx, q, project.WorkspaceID, RunClassRoutine, now)
	if err != nil {
		return in, nil, err
	}
	in.QuietHours = !verdict.Admit

	rows := map[pgtype.UUID]db.ProjectWatchFinding{}
	ids := []pgtype.UUID{}
	for _, f := range open {
		if f.ConfirmedAt.Valid {
			rows[f.ID] = f
			ids = append(ids, f.IssueID)
		}
	}
	facts, err := q.ListWatchFacts(ctx, db.ListWatchFactsParams{WorkspaceID: project.WorkspaceID, Ids: ids})
	if err != nil {
		return in, nil, fmt.Errorf("load issues: %w", err)
	}
	byIssue := map[pgtype.UUID]db.ListWatchFactsRow{}
	for _, f := range facts {
		byIssue[f.ID] = f
	}
	openWork := 0
	for id := range r.snap.InProject {
		if r.results[id].State != watchParked {
			openWork++
		}
	}
	var stuck, rest []watchFinding
	for _, row := range open {
		if !row.ConfirmedAt.Valid {
			continue
		}
		issue, result, fact := r.snap.Issues[row.IssueID], r.results[row.IssueID], byIssue[row.IssueID]
		f := watchFinding{
			ID: row.ID, IssueID: row.IssueID, SquadID: fact.SquadID, Kind: result.Kind, Behind: result.Behind,
			HealCount: int(row.HealCount), LeadWakes: int(row.LeadWakes),
			FirstSeen: row.FirstSeenAt.Time, Confirmed: row.ConfirmedAt.Time, LastHeal: row.LastHealAt.Time, LastWake: row.LastWakeAt.Time, Told: row.ToldAt.Time,
			LastActivity:  latest(fact.LastActivity.Time, issue.DepsClosedAt),
			RuntimeOnline: issue.Last != nil && issue.Last.RuntimeOnline,
			Rearmable:     fact.Rearmable,
			QuotaReopened: fact.ReopenedRunID.Valid && row.LastHealAt.Time.Before(fact.ReopenedRunAt.Time), // once for each deferral
			Reminded:      result.Behind > 0 || openWork == 1,
		}
		if r.snap.Requests[row.IssueID] {
			f.LastActivity = latest(f.LastActivity, r.snap.LastIssueClosedAt)
		}
		if result.State == watchStalled {
			stuck = append(stuck, f)
		} else {
			rest = append(rest, f)
		}
	}
	if in.Leads, err = s.resolveLeads(ctx, q, project, r.snap, stuck); err != nil {
		return in, nil, err
	}
	in.Findings = append(stuck, rest...)
	return in, rows, nil
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (s *ProjectWatchService) reportFailing(ctx context.Context, p db.ListProjectsToWatchRow) {
	if !featureflags.ProjectWatchActEnabled(ctx, s.Tasks.FeatureFlags) {
		return
	}
	project, err := s.Tasks.Queries.GetProjectInWorkspace(ctx, db.GetProjectInWorkspaceParams{ID: p.ID, WorkspaceID: p.WorkspaceID})
	if err == nil {
		_, err = s.notifyFailing(ctx, project)
	}
	if err != nil {
		slog.Warn("project watch: could not report the failure", "project_id", util.UUIDToString(p.ID), "error", err)
	}
}

// ProjectWatchNextStep says who moves a finding next: the platform, a lead or a person.
func ProjectWatchNextStep(f db.ListConfirmedWatchFindingsRow, acting bool) string {
	kind := watchKind(f.Kind)
	switch {
	case watchKindNeedsPerson(kind) || watchKindWaitsForDecision(kind):
		return "person"
	case acting && (kind == watchRunFailedInfra && f.HealCount < watchMaxHeals || kind == watchReleaseMissed && f.HealCount == 0):
		return "platform"
	case acting && f.LeadWakes >= watchMaxLeadWakes:
		return "person"
	}
	return "lead"
}
