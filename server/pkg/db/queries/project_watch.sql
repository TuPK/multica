-- name: ListProjectsToWatch :many
-- The projects the watch reads this tick, the longest unread first. Watched: the
-- workspace and the project are active and an open issue already has agent work (a run,
-- a queue entry, or an agent or squad on a started status). A project that stopped being
-- watched is returned until its row says so, which closes its findings. only_id narrows
-- the read to one project.
SELECT p.id, p.workspace_id,
    (p.status = 'paused' OR ws.company_state = 'paused')::bool AS paused,
    (p.archived_at IS NULL AND p.status NOT IN ('paused', 'completed', 'cancelled')
     AND ws.deletion_pending_at IS NULL AND ws.company_state <> 'paused')::bool AS active,
    has_work.found::bool AS has_work
FROM project p
JOIN workspace ws ON ws.id = p.workspace_id
LEFT JOIN project_watch w ON w.project_id = p.id
CROSS JOIN LATERAL (
    SELECT EXISTS (
        SELECT 1 FROM issue i
        LEFT JOIN issue_status s ON s.workspace_id = i.workspace_id AND s.key = i.status
        WHERE i.project_id = p.id AND i.workspace_id = p.workspace_id AND i.triage_state IS NULL
          AND i.status NOT IN ('done', 'cancelled') AND COALESCE(s.category, '') NOT IN ('done', 'closed')
          AND (i.run_queued
               OR (i.assignee_type IN ('agent', 'squad')
                   AND (i.status IN ('in_progress', 'in_review', 'blocked') OR s.category = 'started'))
               OR EXISTS (SELECT 1 FROM agent_task_queue t WHERE t.issue_id = i.id
                          AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')))
    ) AS found
) has_work
WHERE (sqlc.narg('only_id')::uuid IS NULL OR p.id = sqlc.narg('only_id')::uuid)
  AND ((has_work.found AND p.archived_at IS NULL AND p.status NOT IN ('paused', 'completed', 'cancelled')
       AND ws.deletion_pending_at IS NULL AND ws.company_state <> 'paused')
       OR (w.project_id IS NOT NULL AND w.state NOT IN ('held', 'finished')))
ORDER BY COALESCE(w.evaluated_at, 'epoch'::timestamptz), p.id
LIMIT @page_limit;

-- name: GetProjectWatch :one
SELECT * FROM project_watch WHERE project_id = $1 AND workspace_id = $2;

-- name: UpsertProjectWatch :one
-- A successful read of a project. It clears the error of an earlier read, unless the server
-- acts: then the actions must succeed first (ClearProjectWatchError). act_since is set once:
-- turning the actions off and on again does not make work old.
INSERT INTO project_watch (project_id, workspace_id, state, evaluated_at, no_live_since, act_since)
VALUES (@project_id, @workspace_id, @state, @evaluated_at::timestamptz, sqlc.narg('no_live_since'), CASE WHEN @acting::bool THEN @evaluated_at::timestamptz END)
ON CONFLICT (project_id) DO UPDATE SET
    state = EXCLUDED.state, evaluated_at = EXCLUDED.evaluated_at, no_live_since = EXCLUDED.no_live_since,
    act_since = COALESCE(project_watch.act_since, EXCLUDED.act_since),
    last_error = CASE WHEN @acting::bool THEN project_watch.last_error END,
    error_since = CASE WHEN @acting::bool THEN project_watch.error_since END
RETURNING *;

-- name: ClearProjectWatchError :exec
UPDATE project_watch SET last_error = NULL, error_since = NULL WHERE project_id = @project_id;

-- name: RecordProjectWatchError :exec
-- evaluated_at moves too, so a failing project does not take the front of every tick.
INSERT INTO project_watch (project_id, workspace_id, evaluated_at, last_error, error_since)
VALUES (@project_id, @workspace_id, @evaluated_at::timestamptz, @last_error::text, @evaluated_at::timestamptz)
ON CONFLICT (project_id) DO UPDATE SET
    evaluated_at = EXCLUDED.evaluated_at, last_error = EXCLUDED.last_error,
    error_since = COALESCE(project_watch.error_since, EXCLUDED.error_since);

-- name: ListOpenWatchFindings :many
SELECT * FROM project_watch_finding
WHERE project_id = $1 AND workspace_id = $2 AND resolved_at IS NULL
ORDER BY first_seen_at, id;

-- name: ListConfirmedWatchFindings :many
-- What the project page, the CLI and the stalled wakeup show, oldest first. An issue that
-- moved to another project is left out at once, before the next reading resolves its finding.
SELECT f.*, i.number, i.title, i.status, ws.issue_prefix
FROM project_watch_finding f
JOIN issue i ON i.id = f.issue_id AND i.workspace_id = f.workspace_id AND i.project_id = f.project_id
JOIN workspace ws ON ws.id = f.workspace_id
WHERE f.project_id = $1 AND f.workspace_id = $2 AND f.resolved_at IS NULL AND f.confirmed_at IS NOT NULL
ORDER BY f.first_seen_at, f.id;

-- name: InsertWatchFinding :exec
INSERT INTO project_watch_finding (id, workspace_id, project_id, issue_id, kind, detail, first_seen_at)
VALUES (@id, @workspace_id, @project_id, @issue_id, @kind, @detail, @first_seen_at)
ON CONFLICT (issue_id) WHERE resolved_at IS NULL DO NOTHING;

-- name: ReopenWatchFinding :execrows
-- An issue that stalls again soon after it was freed keeps the counters of its last
-- finding, so rerun, fail, wake cannot go on for ever.
UPDATE project_watch_finding f SET
    resolved_at = NULL, confirmed_at = NULL, first_seen_at = @first_seen_at, kind = @kind, detail = @detail
WHERE f.id = (
    SELECT x.id FROM project_watch_finding x
    WHERE x.issue_id = @issue_id AND x.project_id = @project_id AND x.resolved_at > @resolved_after::timestamptz
    ORDER BY x.resolved_at DESC LIMIT 1);

-- name: UpdateWatchFinding :exec
UPDATE project_watch_finding SET kind = @kind, detail = @detail, first_seen_at = @first_seen_at, confirmed_at = sqlc.narg('confirmed_at')
WHERE id = @id;

-- name: ResolveWatchFindings :exec
UPDATE project_watch_finding SET resolved_at = @resolved_at
WHERE id = ANY(@ids::uuid[]) AND resolved_at IS NULL;

-- name: DeleteOpenWatchFindings :exec
-- A pause stops the clock of every finding: they start again when the project runs.
DELETE FROM project_watch_finding WHERE project_id = $1 AND workspace_id = $2 AND resolved_at IS NULL;

-- name: PurgeWatchFindings :execrows
DELETE FROM project_watch_finding WHERE id IN (
    SELECT id FROM project_watch_finding WHERE resolved_at < @resolved_before::timestamptz ORDER BY resolved_at LIMIT @page_limit);

-- name: DeleteProjectWatch :exec
WITH deleted_findings AS (
    DELETE FROM project_watch_finding WHERE project_watch_finding.project_id = $1 AND project_watch_finding.workspace_id = $2
)
DELETE FROM project_watch WHERE project_watch.project_id = $1 AND project_watch.workspace_id = $2;

-- name: ListWatchIssues :many
-- The open issues of a project, or the ones named in ids (work outside the project that
-- the project waits for). An issue in triage is not the project's work yet, so it is
-- returned only by name. held: no watched project reports on the issue.
SELECT i.id, i.project_id, i.status, i.run_queued,
    COALESCE(i.assignee_type, '')::text AS assignee_type,
    (CASE i.assignee_type
        WHEN 'agent' THEN a.id IS NOT NULL AND a.archived_at IS NULL AND a.runtime_id IS NOT NULL
        WHEN 'squad' THEN sq.archived_at IS NULL AND EXISTS (
            SELECT 1 FROM agent l WHERE l.id = sq.leader_id AND l.archived_at IS NULL AND l.runtime_id IS NOT NULL)
        ELSE false END)::bool AS runner_usable,
    (i.triage_state IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM project_watch w WHERE w.project_id = i.project_id AND w.state NOT IN ('held', 'finished')))::bool AS held,
    EXISTS (SELECT 1 FROM app_action_request r WHERE r.workspace_id = i.workspace_id AND r.issue_id = i.id
        AND r.status = 'pending' AND r.expires_at > @now::timestamptz)::bool AS app_action_pending,
    ended.n::int AS ended_since_change,
    COALESCE(ended.first_at, 'epoch'::timestamptz)::timestamptz AS first_ended_since_change
FROM issue i
LEFT JOIN issue_status s ON s.workspace_id = i.workspace_id AND s.key = i.status
LEFT JOIN agent a ON i.assignee_type = 'agent' AND a.id = i.assignee_id
LEFT JOIN squad sq ON i.assignee_type = 'squad' AND sq.id = i.assignee_id
CROSS JOIN LATERAL (
    SELECT max(t.created_at) AS at FROM issue_status_transition t
    WHERE t.workspace_id = i.workspace_id AND t.issue_id = i.id) changed
CROSS JOIN LATERAL (
    SELECT count(*) AS n, min(t.completed_at) AS first_at FROM agent_task_queue t
    WHERE t.issue_id = i.id AND t.completed_at > COALESCE(changed.at, i.created_at)
      AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')) ended
WHERE i.workspace_id = @workspace_id
  AND ((i.project_id = @project_id AND i.triage_state IS NULL) OR i.id = ANY(@ids::uuid[]))
  AND i.status NOT IN ('done', 'cancelled') AND COALESCE(s.category, '') NOT IN ('done', 'closed');

-- name: ListWatchWaits :many
-- What each issue waits for: its blockers, its place in the run queue and its sub-issues.
-- closed_at means something only when closed. running: a run of the
-- other issue goes on; the queue waits for it even after the issue closed.
WITH edge AS (
    SELECT b.issue_id, b.blocker_issue_id AS other_id, 'blocker'::text AS kind
    FROM effective_issue_blocker b WHERE b.workspace_id = @workspace_id AND b.issue_id = ANY(@ids::uuid[])
    UNION ALL
    SELECT i.id, x.id, 'queue' FROM issue i CROSS JOIN LATERAL unnest(i.run_after_issue_ids) AS x(id)
    WHERE i.id = ANY(@ids::uuid[]) AND i.run_queued
    UNION ALL
    SELECT c.parent_issue_id, c.id, 'child' FROM issue c
    WHERE c.workspace_id = @workspace_id AND c.parent_issue_id = ANY(@ids::uuid[])
)
SELECT e.issue_id, e.other_id, e.kind,
    (o.status IN ('done', 'cancelled') OR COALESCE(s.category, '') IN ('done', 'closed'))::bool AS closed,
    COALESCE((SELECT max(t.created_at) FROM issue_status_transition t
              WHERE t.workspace_id = o.workspace_id AND t.issue_id = o.id), o.updated_at)::timestamptz AS closed_at,
    EXISTS (SELECT 1 FROM agent_task_queue t WHERE t.issue_id = o.id
        AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')
        AND t.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory'))::bool AS running
FROM edge e
JOIN issue o ON o.id = e.other_id AND o.workspace_id = @workspace_id
LEFT JOIN issue_status s ON s.workspace_id = o.workspace_id AND s.key = o.status;

-- name: ListWatchBusyRooms :many
-- Queued issues that yield to a run of their room. Keep the room rule equal to
-- ListReleasableQueuedIssues.
SELECT i.id FROM issue i
LEFT JOIN agent ia ON ia.id = i.assignee_id AND i.assignee_type = 'agent'
WHERE i.id = ANY(@ids::uuid[]) AND i.run_queued AND i.project_id IS NOT NULL
  AND EXISTS (
    SELECT 1 FROM issue r
    LEFT JOIN agent ra ON ra.id = r.assignee_id AND r.assignee_type = 'agent'
    WHERE r.workspace_id = i.workspace_id AND r.project_id = i.project_id AND NOT r.run_queued
      AND (
        COALESCE(CASE WHEN i.assignee_type = 'squad' THEN i.assignee_id END, ia.home_squad_id) IS NULL
        OR COALESCE(CASE WHEN r.assignee_type = 'squad' THEN r.assignee_id END, ra.home_squad_id) IS NULL
        OR COALESCE(CASE WHEN i.assignee_type = 'squad' THEN i.assignee_id END, ia.home_squad_id)
           = COALESCE(CASE WHEN r.assignee_type = 'squad' THEN r.assignee_id END, ra.home_squad_id))
      AND EXISTS (
        SELECT 1 FROM agent_task_queue t
        WHERE t.issue_id = r.id AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')
          AND t.status IN ('queued', 'dispatched', 'running', 'waiting_local_directory')));

-- name: ListWatchRuns :many
-- The unfinished runs of the issues, and the run of each that ended last. Checks and
-- shadow runs are not work on the issue.
WITH work AS (
    SELECT t.*, (t.status IN ('queued', 'dispatched', 'running', 'deferred', 'waiting_local_directory')) AS unfinished,
        row_number() OVER (
            PARTITION BY t.issue_id, (t.status IN ('queued', 'dispatched', 'running', 'deferred', 'waiting_local_directory'))
            ORDER BY t.completed_at DESC NULLS LAST, t.created_at DESC) AS nth
    FROM agent_task_queue t
    WHERE t.issue_id = ANY(@ids::uuid[])
      AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')
)
SELECT t.id, t.issue_id, t.status, COALESCE(t.failure_reason, '')::text AS failure_reason,
    t.created_at, COALESCE(t.started_at, t.dispatched_at) AS started_at, t.completed_at, t.fire_at,
    t.unfinished::bool AS unfinished,
    COALESCE(t.cancelled_by_type = 'member', false)::bool AS cancelled_by_person,
    (t.context->>'wakeup_system' IS NOT DISTINCT FROM 'project_watch')::bool AS from_watch,
    COALESCE(r.status = 'online' AND COALESCE(r.last_seen_at, r.updated_at) >= @online_since::timestamptz, false)::bool AS runtime_online,
    EXISTS (SELECT 1 FROM budget_hold h WHERE h.task_id = t.id AND h.released_at IS NULL)::bool AS budget_held,
    (t.unfinished AND EXISTS (SELECT 1 FROM agent_task_queue o WHERE o.agent_id = t.agent_id AND o.id <> t.id
        AND o.status IN ('dispatched', 'running', 'waiting_local_directory')))::bool AS agent_busy,
    (t.unfinished AND EXISTS (SELECT 1 FROM agent_task_queue o WHERE o.runtime_id = t.runtime_id AND o.id <> t.id
        AND o.status IN ('dispatched', 'running')))::bool AS other_run_on_runtime
FROM work t
LEFT JOIN agent a ON a.id = t.agent_id
LEFT JOIN agent_runtime r ON r.id = COALESCE(a.runtime_id, t.runtime_id)
WHERE t.unfinished OR t.nth = 1;

-- name: ListWatchWakeups :many
-- The wakeups a person or an agent set, without the stalled rule: it watches other
-- issues. A disabled one counts only when it was given up after the last run began.
SELECT w.issue_id, w.kind, w.mode, w.enabled, w.next_fire_at, w.expires_at, COALESCE(w.on_timeout, '')::text AS on_timeout,
    COALESCE(w.condition->>'type', '')::text AS condition_type, COALESCE(w.condition->>'issue_id', '')::text AS waits_on,
    GREATEST(w.created_at, fired.created_at)::timestamptz AS armed_at
FROM issue_wakeup w
LEFT JOIN agent_task_queue fired ON fired.id = w.last_task_id
WHERE w.workspace_id = @workspace_id AND w.issue_id = ANY(@ids::uuid[]) AND w.system_rule IS NULL
  AND COALESCE(w.condition->>'type', '') <> 'stalled'
  AND (w.enabled OR w.updated_at >= (
      SELECT max(t.created_at) FROM agent_task_queue t WHERE t.issue_id = w.issue_id AND t.completed_at IS NOT NULL));

-- name: ListWatchRequests :many
-- The request of each squad: the open issue its leader ran on last. The watch may put its
-- run on any stalled issue, which does not make that issue a request.
SELECT DISTINCT ON (COALESCE(t.squad_id, t.usage_squad_id, a.home_squad_id, a.id)) t.issue_id::uuid AS issue_id
FROM agent_task_queue t
JOIN agent a ON a.id = t.agent_id
WHERE t.issue_id = ANY(@ids::uuid[]) AND t.is_leader_task
  AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')
  AND t.context->>'wakeup_system' IS DISTINCT FROM 'project_watch'
ORDER BY COALESCE(t.squad_id, t.usage_squad_id, a.home_squad_id, a.id), t.created_at DESC;

-- name: ListWatchPendingProposals :many
SELECT p.issue_id, COALESCE(i.description, '')::text AS description
FROM proposal p JOIN issue i ON i.id = p.issue_id AND i.workspace_id = p.workspace_id
WHERE p.workspace_id = @workspace_id AND p.state = 'pending';

-- name: GetWatchLastIssueClosed :one
-- 'epoch' when the project closed none.
SELECT COALESCE(max(t.created_at), 'epoch'::timestamptz)::timestamptz
FROM issue i
JOIN issue_status_transition t ON t.workspace_id = i.workspace_id AND t.issue_id = i.id AND t.to_status_key = i.status
LEFT JOIN issue_status s ON s.workspace_id = i.workspace_id AND s.key = i.status
WHERE i.workspace_id = @workspace_id AND i.project_id = @project_id
  AND (i.status IN ('done', 'cancelled') OR s.category IN ('done', 'closed'));

-- name: CountProjectWatchStates :many
SELECT state, count(*) AS projects FROM project_watch GROUP BY state;
