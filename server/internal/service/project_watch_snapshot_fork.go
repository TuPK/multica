package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// watchExternalMax bounds the issues outside a project that its snapshot follows.
const watchExternalMax = 500

var errWatchTooManyWaits = errors.New("the project waits for more than 500 issues outside it")

// loadWatchSnapshot reads the open issues of a project and everything they wait for,
// through any number of other projects. Each round costs the same queries for any number
// of issues; a second round runs only when an issue waits for one outside the project.
func loadWatchSnapshot(ctx context.Context, tx pgx.Tx, ws, project pgtype.UUID, now time.Time) (watchSnapshot, error) {
	q := db.New(tx)
	snap := watchSnapshot{Issues: map[pgtype.UUID]watchIssue{}, InProject: map[pgtype.UUID]bool{}, Requests: map[pgtype.UUID]bool{}}
	at := pgtype.Timestamptz{Time: now, Valid: true}

	proposals, err := watchProposalWaits(ctx, q, ws)
	if err != nil {
		return snap, err
	}
	company, err := CompanyVerdict(ctx, q, ws, RunClassDelegated, now)
	if err != nil {
		return snap, err
	}
	load := func(projectID pgtype.UUID, ids []pgtype.UUID) ([]pgtype.UUID, error) {
		rows, err := q.ListWatchIssues(ctx, db.ListWatchIssuesParams{Now: at, WorkspaceID: ws, ProjectID: projectID, Ids: ids})
		if err != nil {
			return nil, fmt.Errorf("load issues: %w", err)
		}
		round := make(map[pgtype.UUID]*watchIssue, len(rows))
		loaded := make([]pgtype.UUID, 0, len(rows))
		for _, r := range rows {
			round[r.ID] = &watchIssue{
				ID: r.ID, Status: r.Status, Backlog: r.Status == issuestatus.Backlog, RunQueued: r.RunQueued,
				ProjectHeld: r.Held, AssigneeType: r.AssigneeType, RunnerUsable: r.RunnerUsable,
				ProposalPending: proposals.own[r.ID] || (r.Status == issuestatus.Blocked && proposals.mentioned[r.ID]), AppActionPending: r.AppActionPending,
				EndedSinceChange: int(r.EndedSinceChange), FirstEndedSinceChange: r.FirstEndedSinceChange.Time,
			}
			loaded = append(loaded, r.ID)
			if projectID.Valid {
				snap.InProject[r.ID] = true
			}
		}
		waits, err := loadWatchRound(ctx, q, ws, loaded, round, now, !company.Admit)
		if err != nil {
			return nil, err
		}
		for id, issue := range round {
			snap.Issues[id] = *issue
		}
		return waits, nil
	}

	waits, err := load(project, []pgtype.UUID{})
	if err != nil {
		return snap, err
	}
	asked := map[pgtype.UUID]bool{}
	for {
		var next []pgtype.UUID
		for _, id := range waits {
			if _, known := snap.Issues[id]; !known && !asked[id] {
				asked[id] = true
				next = append(next, id)
			}
		}
		if len(next) == 0 {
			break
		}
		if len(asked) > watchExternalMax {
			return snap, errWatchTooManyWaits
		}
		if waits, err = load(pgtype.UUID{}, next); err != nil {
			return snap, err
		}
	}

	inProject := make([]pgtype.UUID, 0, len(snap.InProject))
	for id := range snap.InProject {
		inProject = append(inProject, id)
	}
	requests, err := q.ListWatchRequests(ctx, inProject)
	if err != nil {
		return snap, fmt.Errorf("load requests: %w", err)
	}
	for _, id := range requests {
		snap.Requests[id] = true
	}
	closed, err := q.GetWatchLastIssueClosed(ctx, db.GetWatchLastIssueClosedParams{WorkspaceID: ws, ProjectID: project})
	if err != nil {
		return snap, fmt.Errorf("load the last closed issue: %w", err)
	}
	snap.LastIssueClosedAt = closed.Time
	return snap, nil
}

// loadWatchRound fills in the waits, runs and wakeups of one round of issues and returns
// the open issues they wait for.
func loadWatchRound(ctx context.Context, q *db.Queries, ws pgtype.UUID, ids []pgtype.UUID, round map[pgtype.UUID]*watchIssue, now time.Time, quiet bool) ([]pgtype.UUID, error) {
	var open []pgtype.UUID
	waits, err := q.ListWatchWaits(ctx, db.ListWatchWaitsParams{WorkspaceID: ws, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("load waits: %w", err)
	}
	for _, w := range waits {
		issue := round[w.IssueID]
		if w.Closed {
			if w.ClosedAt.Time.After(issue.DepsClosedAt) {
				issue.DepsClosedAt = w.ClosedAt.Time
			}
			if w.Kind == "queue" && w.Running {
				issue.RoomBusy = true
			}
			continue
		}
		open = append(open, w.OtherID)
		switch w.Kind {
		case "blocker":
			issue.BlockedBy = append(issue.BlockedBy, w.OtherID)
		case "queue":
			issue.RunAfter = append(issue.RunAfter, w.OtherID)
		default:
			issue.Children = append(issue.Children, w.OtherID)
		}
	}
	busy, err := q.ListWatchBusyRooms(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load busy rooms: %w", err)
	}
	for _, id := range busy {
		round[id].RoomBusy = true
	}

	online := now.Add(-time.Duration(RuntimeClaimFreshnessSeconds * float64(time.Second)))
	runs, err := q.ListWatchRuns(ctx, db.ListWatchRunsParams{Ids: ids, OnlineSince: pgtype.Timestamptz{Time: online, Valid: true}})
	if err != nil {
		return nil, fmt.Errorf("load runs: %w", err)
	}
	for _, r := range runs {
		run := watchRun{
			ID: r.ID, Status: r.Status, FailureReason: r.FailureReason,
			CreatedAt: r.CreatedAt.Time, StartedAt: r.StartedAt.Time, CompletedAt: r.CompletedAt.Time, FireAt: r.FireAt.Time,
			RuntimeOnline: r.RuntimeOnline, AgentBusy: r.AgentBusy, OtherRunOnRuntime: r.OtherRunOnRuntime,
			BudgetHeld: r.BudgetHeld, QuietHeld: quiet, CancelledByPerson: r.CancelledByPerson, FromWatch: r.FromWatch,
		}
		if issue := round[r.IssueID]; r.Unfinished {
			issue.Active = append(issue.Active, run)
		} else {
			issue.Last = &run
		}
	}

	wakeups, err := q.ListWatchWakeups(ctx, db.ListWatchWakeupsParams{WorkspaceID: ws, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("load wakeups: %w", err)
	}
	for _, w := range wakeups {
		wake := watchWakeup{
			Timer: w.Kind != "event", Recurring: w.Kind == "every" || w.Kind == "cron", Enabled: w.Enabled,
			NextFireAt: w.NextFireAt.Time, ExpiresAt: w.ExpiresAt.Time, ArmedAt: w.ArmedAt.Time, WakesOnTimeout: w.OnTimeout == "wake",
		}
		if w.ConditionType == "other_issue" {
			// A rule whose issue has closed has fired or never will, so only an open one counts.
			if id, err := util.ParseUUID(w.WaitsOn); err == nil {
				wake.WaitsOn = id
				if w.Enabled {
					open = append(open, id)
				}
			}
		}
		round[w.IssueID].Wakeups = append(round[w.IssueID].Wakeups, wake)
	}
	return open, nil
}

type watchProposals struct{ own, mentioned map[pgtype.UUID]bool }

// watchProposalWaits finds the issues that wait for a decision: each open proposal, and
// the blocked issues it mentions, which is what a decision resumes (resumeWaitingIssues).
func watchProposalWaits(ctx context.Context, q *db.Queries, ws pgtype.UUID) (watchProposals, error) {
	waits := watchProposals{own: map[pgtype.UUID]bool{}, mentioned: map[pgtype.UUID]bool{}}
	rows, err := q.ListWatchPendingProposals(ctx, ws)
	if err != nil {
		return waits, fmt.Errorf("load proposals: %w", err)
	}
	for _, r := range rows {
		waits.own[r.IssueID] = true
		for _, m := range issueMentionPattern.FindAllStringSubmatch(r.Description, -1) {
			if id, err := util.ParseUUID(m[1]); err == nil {
				waits.mentioned[id] = true
			}
		}
	}
	return waits, nil
}
