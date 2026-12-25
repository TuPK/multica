package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/protocol"
)

// errWatchChanged ends an action whose reason is gone: the issue moves again, the project
// was paused, or another server acted first.
var errWatchChanged = errors.New("the project changed since it was read")

// inAction runs one action. It gives up at once when somebody holds a row it needs, so it
// never makes a person's change wait and cannot be the one a deadlock hurts.
func (s *ProjectWatchService) inAction(ctx context.Context, act func(tx pgx.Tx, q *db.Queries) error) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, watchProjectBudget)
	defer cancel()
	tx, err := s.Tasks.TxStarter.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, "SET LOCAL lock_timeout = '50ms'"); err != nil {
		return false, err
	}
	if err = act(tx, db.New(tx)); err == nil {
		err = tx.Commit(ctx)
	}
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, errWatchChanged):
		return false, nil
	case errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "23505"): // the row is held, or the run exists
		return false, nil
	}
	return err == nil, err
}

// lockTaskOwners takes the rows a new run of the agent needs, in the order every enqueue
// does (AGENTS.md, Row Lock Order).
func lockTaskOwners(ctx context.Context, tx pgx.Tx, agent db.Agent, issue pgtype.UUID) error {
	var alive bool
	err := tx.QueryRow(ctx, "SELECT lock_task_owner_rows(a.id, $2, $3) FROM agent a WHERE a.id = $1 FOR KEY SHARE OF a", agent.ID, issue, agent.RuntimeID).Scan(&alive)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !alive) {
		return errWatchChanged
	}
	return err
}

// recheck reads the project again under the action's locks and returns the verdicts. The
// project cannot be paused until the action ends.
func (s *ProjectWatchService) recheck(ctx context.Context, tx pgx.Tx, q *db.Queries, ws, project pgtype.UUID) (watchSnapshot, map[pgtype.UUID]watchResult, error) {
	p, err := q.LockWatchedProject(ctx, db.LockWatchedProjectParams{ID: project, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (p.ArchivedAt.Valid || p.Status == "paused" || p.Status == "completed" || p.Status == "cancelled")) {
		return watchSnapshot{}, nil, errWatchChanged
	}
	if err != nil {
		return watchSnapshot{}, nil, fmt.Errorf("lock the project: %w", err)
	}
	paused, err := CompanyIsPaused(ctx, q, ws)
	if err != nil {
		return watchSnapshot{}, nil, err
	}
	if paused {
		return watchSnapshot{}, nil, errWatchChanged
	}
	now := s.now()
	snap, err := loadWatchSnapshot(ctx, tx, ws, project, now)
	if err != nil {
		return snap, nil, err
	}
	return snap, classifyProject(snap, now), nil
}

// heal runs a repair of one finding, when the issue still stands still for the same reason.
func (s *ProjectWatchService) heal(ctx context.Context, f db.ProjectWatchFinding, agent *db.Agent, repair func(q *db.Queries, issue watchIssue) error) (bool, error) {
	return s.inAction(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if agent != nil {
			if err := lockTaskOwners(ctx, tx, *agent, f.IssueID); err != nil {
				return err
			}
		}
		snap, results, err := s.recheck(ctx, tx, q, f.WorkspaceID, f.ProjectID)
		if err != nil {
			return err
		}
		if !snap.InProject[f.IssueID] || string(results[f.IssueID].Kind) != f.Kind {
			return errWatchChanged
		}
		if err := s.countHeal(ctx, q, f, f.HealCount+1); err != nil {
			return err
		}
		return repair(q, snap.Issues[f.IssueID])
	})
}

func (s *ProjectWatchService) countHeal(ctx context.Context, q *db.Queries, f db.ProjectWatchFinding, count int32) error {
	n, err := q.ClaimWatchHeal(ctx, db.ClaimWatchHealParams{ID: f.ID, Expected: f.HealCount, HealCount: count, Now: watchTime(s.now())})
	if err == nil && n == 0 {
		err = errWatchChanged
	}
	return err
}

// retryRun runs failed work again as the retry the platform makes by itself, so the new
// run keeps the person, the budget and the pauses of the one that failed.
func (s *ProjectWatchService) retryRun(ctx context.Context, f db.ProjectWatchFinding) (bool, error) {
	var detail watchDetail
	if err := json.Unmarshal(f.Detail, &detail); err != nil {
		return false, err
	}
	id, err := util.ParseUUID(detail.LastRunID)
	if err != nil {
		return false, fmt.Errorf("the finding names no run: %w", err)
	}
	parent, err := s.Tasks.Queries.GetAgentTask(ctx, id)
	if err != nil {
		return false, fmt.Errorf("load the failed run: %w", err)
	}
	if parent.AutopilotRunID.Valid || IsTriageTask(parent) {
		// Its own scheduler repeats it, so the lead decides what the issue needs.
		return false, s.countHealOnly(ctx, f, watchMaxHeals)
	}
	agent, err := s.Tasks.Queries.GetAgent(ctx, parent.AgentID)
	if err != nil {
		return false, fmt.Errorf("load the agent: %w", err)
	}
	overlay, err := s.Tasks.buildRuntimeMCPOverlay(ctx, parent.OriginatorUserID, agent)
	if err != nil {
		return false, err
	}
	reason := parent.FailureReason.String
	provider := runtimeProviderForFailure(ctx, s.Tasks.Queries, reason, parent.RuntimeID)
	fireAt := s.Tasks.retryFireAt(ctx, parent, provider, reason, parent.Error.String, s.now())

	var child db.AgentTaskQueue
	var moved *db.Issue
	did, err := s.heal(ctx, f, &agent, func(q *db.Queries, issue watchIssue) error {
		if issue.Last == nil || issue.Last.ID != parent.ID {
			return errWatchChanged
		}
		if moved, err = s.restoreStatus(ctx, q, f, parent); err != nil {
			return err
		}
		child, err = q.CreateRetryTask(ctx, db.CreateRetryTaskParams{
			NewTaskID: dbid.NewV7(), ID: parent.ID, FireAt: fireAt, MaxAttempts: pgtype.Int4{Int32: parent.Attempt + 1, Valid: true},
			RuntimeMcpOverlay: overlay.Overlay, RuntimeConnectedApps: overlay.ConnectedApps,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errWatchChanged
		}
		if err != nil {
			return fmt.Errorf("create the retry: %w", err)
		}
		if err := transferPendingSourceContextToRetry(ctx, q, parent, child); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return q.CopyChannelTaskDelivery(ctx, db.CopyChannelTaskDeliveryParams{ChildTaskID: child.ID, ParentTaskID: parent.ID})
	})
	if !did || err != nil {
		return false, err
	}
	if moved != nil {
		s.Tasks.broadcastIssueUpdated(ctx, *moved, issuestatus.Blocked)
	}
	if child.Status == "queued" {
		s.Tasks.broadcastTaskEvent(ctx, protocol.EventTaskQueued, child)
		s.Tasks.NotifyTaskEnqueued(ctx, child)
	}
	return true, nil
}

func (s *ProjectWatchService) countHealOnly(ctx context.Context, f db.ProjectWatchFinding, count int32) error {
	_, err := s.inAction(ctx, func(_ pgx.Tx, q *db.Queries) error { return s.countHeal(ctx, q, f, count) })
	return err
}

// restoreStatus takes back the blocked status the platform gave the issue when this run
// failed for good. One that a person or the agent set stays.
func (s *ProjectWatchService) restoreStatus(ctx context.Context, q *db.Queries, f db.ProjectWatchFinding, failed db.AgentTaskQueue) (*db.Issue, error) {
	last, err := q.GetWatchLastTransition(ctx, db.GetWatchLastTransitionParams{WorkspaceID: f.WorkspaceID, IssueID: f.IssueID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load the last status change: %w", err)
	}
	if last.ToStatusKey != issuestatus.Blocked || last.TaskID != failed.ID || last.CreatedAt.Time.Before(failed.CompletedAt.Time) {
		return nil, nil
	}
	if err := WithActorSession(ctx, q, GovernanceActor{Type: GovernanceActorSystem}, pgtype.UUID{}); err != nil {
		return nil, err
	}
	issue, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{ID: f.IssueID, WorkspaceID: f.WorkspaceID, Status: "in_progress"})
	if err != nil {
		return nil, fmt.Errorf("restore the status: %w", err)
	}
	return &issue, nil
}

// rearmRelease repeats the signal that everything the issue waited for is done.
func (s *ProjectWatchService) rearmRelease(ctx context.Context, f db.ProjectWatchFinding) (bool, error) {
	return s.heal(ctx, f, nil, func(q *db.Queries, _ watchIssue) error {
		return changedOne(q.RearmBlockerRelease(ctx, f.IssueID))
	})
}

// promoteDeferred starts a run now that waits for a usage limit which is open again. The
// ordinary promotion of due runs does the rest.
func (s *ProjectWatchService) promoteDeferred(ctx context.Context, f db.ProjectWatchFinding) (bool, error) {
	return s.heal(ctx, f, nil, func(q *db.Queries, _ watchIssue) error {
		facts, err := q.ListWatchFacts(ctx, db.ListWatchFactsParams{WorkspaceID: f.WorkspaceID, Ids: []pgtype.UUID{f.IssueID}})
		if err != nil {
			return err
		}
		if len(facts) == 0 || !facts[0].ReopenedRunID.Valid {
			return errWatchChanged
		}
		return changedOne(q.PromoteWatchRun(ctx, facts[0].ReopenedRunID))
	})
}

func changedOne(n int64, err error) error {
	if err == nil && n == 0 {
		return errWatchChanged
	}
	return err
}
