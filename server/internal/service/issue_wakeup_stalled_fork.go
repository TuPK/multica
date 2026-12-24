package service

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	stalledIdleDefault    = 20
	stalledIdleMin        = 5
	stalledIdleMax        = 1440
	stalledObservationMax = 20
)

// validateStalledCondition normalizes a stalled condition. The rule watches the
// project of the issue that carries it, so that issue needs one. The condition
// is polled only: there is no event that says a run was missing.
func validateStalledCondition(ctx context.Context, tx pgx.Tx, issue db.Issue, c WakeupCondition) (json.RawMessage, []string, error) {
	if !issue.ProjectID.Valid {
		return nil, nil, badCondition("stalled needs an issue in a project")
	}
	minutes := c.IdleMinutes
	switch {
	case minutes == 0:
		minutes = stalledIdleDefault
	case minutes < stalledIdleMin || minutes > stalledIdleMax:
		return nil, nil, badCondition("idle_minutes must be between " + strconv.Itoa(stalledIdleMin) + " and " + strconv.Itoa(stalledIdleMax))
	}
	normalized, _ := json.Marshal(WakeupCondition{Type: c.Type, IdleMinutes: minutes})
	return normalized, nil, nil
}

// evaluateStalled finds the other issues of the rule's project that nobody is
// working on and nothing is waiting for. The fingerprint is the sorted id list,
// so the rule wakes its agent when that set changes, not on every poll.
func (s *IssueWakeupService) evaluateStalled(ctx context.Context, tx pgx.Tx, w db.IssueWakeup, c WakeupCondition) (bool, string, map[string]any, error) {
	idle := c.IdleMinutes
	if idle == 0 {
		idle = stalledIdleDefault
	}
	if met, fingerprint, observed, handled, err := s.stalledFromWatch(ctx, tx, w, int(idle)); handled || err != nil {
		return met, fingerprint, observed, err
	}
	q := db.New(tx)
	started, err := issuestatus.ExpandCategories(ctx, q, w.WorkspaceID, []string{issuestatus.CategoryStarted})
	if err != nil {
		return false, "", nil, err
	}
	// An unstarted issue that never ran is queued on purpose, not stalled.
	unstarted, err := issuestatus.ExpandCategories(ctx, q, w.WorkspaceID, []string{issuestatus.CategoryUnstarted})
	if err != nil {
		return false, "", nil, err
	}
	rows, err := tx.Query(ctx, `SELECT i.id, ws.issue_prefix||'-'||i.number, i.status,
			floor(extract(epoch FROM now() - GREATEST(i.updated_at, COALESCE(t.last_done, i.updated_at))) / 60)::int
		FROM issue i
		JOIN workspace ws ON ws.id = i.workspace_id
		JOIN issue self ON self.id = $3 AND self.workspace_id = i.workspace_id AND self.project_id = i.project_id
		CROSS JOIN LATERAL (
			SELECT count(*) AS n, max(completed_at) AS last_done,
				COALESCE(bool_or(status IN ('queued','dispatched','running','deferred','waiting_local_directory')), false) AS active
			FROM agent_task_queue WHERE issue_id = i.id) t
		WHERE i.workspace_id = $1 AND i.id <> $3 AND i.triage_state IS NULL
		  AND (i.status = ANY($4::text[]) OR (i.status = ANY($5::text[]) AND t.n > 0))
		  AND NOT t.active
		  AND NOT issue_has_open_blockers(i.workspace_id, i.id)
		  AND NOT EXISTS (SELECT 1 FROM issue_wakeup x WHERE x.issue_id = i.id AND x.enabled)
		  AND GREATEST(i.updated_at, COALESCE(t.last_done, i.updated_at)) < now() - make_interval(mins => $2)
		ORDER BY i.id`, w.WorkspaceID, idle, w.IssueID, started, unstarted)
	if err != nil {
		return false, "", nil, err
	}
	defer rows.Close()
	var ids []string
	stalled := []map[string]any{}
	for rows.Next() {
		var id pgtype.UUID
		var identifier, status string
		var minutes int
		if err = rows.Scan(&id, &identifier, &status, &minutes); err != nil {
			return false, "", nil, err
		}
		ids = append(ids, util.UUIDToString(id))
		if len(stalled) < stalledObservationMax {
			stalled = append(stalled, map[string]any{"identifier": identifier, "status": status, "idle_minutes": minutes})
		}
	}
	if err = rows.Err(); err != nil {
		return false, "", nil, err
	}
	return len(ids) > 0, strings.Join(ids, ","), map[string]any{"stalled": stalled, "total": len(ids)}, nil
}
