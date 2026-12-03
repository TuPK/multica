package fleet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NoQueue is the QueueReader of a platform with no queue DSN. It is not
// Available, so Sweep logs and reports it and makes no idle decision.
type NoQueue struct{}

// Available implements QueueReader.
func (NoQueue) Available() bool { return false }

// Work implements QueueReader: no work, and no claim that the queue is empty.
func (NoQueue) Work(context.Context, []string) (map[string]Work, error) {
	return map[string]Work{}, nil
}

// PGQueue reads the task queue from the Delegora server database. Its
// connections are read-only: the session setting default_transaction_read_only
// makes the database refuse any write.
type PGQueue struct{ pool *pgxpool.Pool }

// NewPGQueue connects to the server database for reading. The returned error
// never contains the DSN.
func NewPGQueue(ctx context.Context, dsn string) (*PGQueue, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("fleet: the queue DSN cannot be parsed")
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("fleet: the queue database cannot be opened")
	}
	return &PGQueue{pool: pool}, nil
}

// Close releases the connections.
func (q *PGQueue) Close() { q.pool.Close() }

// Available implements QueueReader.
func (*PGQueue) Available() bool { return true }

// recentWindow bounds how far back a finished task counts as activity.
const recentWindow = 6 * time.Hour

const workQuery = `
SELECT a.workspace_id::text,
       count(*) FILTER (WHERE t.status = 'queued'),
       count(*) FILTER (WHERE t.status IN ('dispatched', 'running')),
       max(coalesce(t.completed_at, t.started_at, t.dispatched_at, t.created_at))
FROM agent_task_queue t
JOIN agent a ON a.id = t.agent_id
WHERE a.workspace_id = ANY($1::uuid[])
  AND (t.status IN ('queued', 'dispatched', 'running') OR t.completed_at > now() - $2::interval)
GROUP BY a.workspace_id`

// Work implements QueueReader with one read-only query.
func (q *PGQueue) Work(ctx context.Context, workspaceIDs []string) (map[string]Work, error) {
	out := map[string]Work{}
	if len(workspaceIDs) == 0 {
		return out, nil
	}
	rows, err := q.pool.Query(ctx, workQuery, workspaceIDs, fmt.Sprintf("%d seconds", int(recentWindow.Seconds())))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ws string
		var w Work
		var last *time.Time
		if err := rows.Scan(&ws, &w.Queued, &w.Running, &last); err != nil {
			return nil, err
		}
		if last != nil {
			w.LastActivity = *last
		}
		out[ws] = w
	}
	return out, rows.Err()
}
