-- What the project watch reads and writes when it acts (docs/specs/project-watch, section 6).

-- name: LockWatchedProject :one
-- The project while an action commits. A pause waits for the action or the action sees it.
SELECT * FROM project WHERE id = @id AND workspace_id = @workspace_id FOR SHARE;

-- name: ListWatchFacts :many
-- What decides the next step for each issue, beyond the snapshot. rearmable: the platform
-- can repeat the signal that its blockers are done. reopened_run_id: a run deferred for a
-- usage limit, when a later run on the same runtime and model succeeded.
SELECT i.id, i.number, ws.issue_prefix, i.status,
    GREATEST(i.created_at, moved.at, worked.at)::timestamptz AS last_activity,
    COALESCE(CASE WHEN i.assignee_type = 'squad' THEN i.assignee_id END, a.home_squad_id) AS squad_id,
    (i.status <> 'backlog' AND NOT issue_has_open_blockers(i.workspace_id, i.id) AND EXISTS (
        SELECT 1 FROM issue_wakeup w WHERE w.issue_id = i.id AND w.system_rule = 'blockers_done' AND w.enabled))::bool AS rearmable,
    reopened.id AS reopened_run_id, reopened.created_at AS reopened_run_at
FROM issue i
JOIN workspace ws ON ws.id = i.workspace_id
LEFT JOIN agent a ON i.assignee_type = 'agent' AND a.id = i.assignee_id
CROSS JOIN LATERAL (SELECT max(t.created_at) AS at FROM issue_status_transition t
    WHERE t.workspace_id = i.workspace_id AND t.issue_id = i.id) moved
CROSS JOIN LATERAL (SELECT max(GREATEST(t.created_at, t.completed_at)) AS at FROM agent_task_queue t WHERE t.issue_id = i.id) worked
LEFT JOIN LATERAL (
    SELECT d.id, d.created_at FROM agent_task_queue d
    JOIN agent da ON da.id = d.agent_id
    JOIN agent_task_queue failed ON failed.id = d.retry_of_task_id
        AND failed.failure_reason IN ('agent_error.provider_quota_limit', 'agent_error.provider_capacity_or_rate_limit')
    WHERE d.issue_id = i.id AND d.status = 'deferred' AND EXISTS (
        SELECT 1 FROM agent_task_queue ok JOIN agent oa ON oa.id = ok.agent_id
        WHERE ok.runtime_id = d.runtime_id AND ok.status = 'completed' AND ok.started_at > d.created_at
          AND oa.model IS NOT DISTINCT FROM da.model)
    ORDER BY d.created_at LIMIT 1) reopened ON true
WHERE i.workspace_id = @workspace_id AND i.id = ANY(@ids::uuid[]);

-- name: ClaimWatchHeal :execrows
-- Counts a repair, unless another server or a new reading changed the finding.
UPDATE project_watch_finding SET heal_count = @heal_count, last_heal_at = @now::timestamptz
WHERE id = @id AND heal_count = @expected AND resolved_at IS NULL;

-- name: GetWatchLastTransition :one
SELECT to_status_key, task_id, created_at FROM issue_status_transition
WHERE workspace_id = @workspace_id AND issue_id = @issue_id ORDER BY seq DESC LIMIT 1;

-- name: RearmBlockerRelease :execrows
UPDATE issue_wakeup SET condition_state = '', next_fire_at = clock_timestamp(), updated_at = clock_timestamp()
WHERE issue_id = @issue_id AND system_rule = 'blockers_done' AND enabled;

-- name: PromoteWatchRun :execrows
UPDATE agent_task_queue SET fire_at = clock_timestamp() WHERE id = @id AND status = 'deferred' AND fire_at > clock_timestamp();

-- name: ListWatchLeads :many
-- The leads that can take work: the leaders of the squads named, and the agent that leads
-- the project, whose squad_id is NULL.
SELECT sq.id AS squad_id, a.id AS agent_id, sq.autonomy_level::int AS autonomy_level,
    COALESCE(r.status = 'online' AND COALESCE(r.last_seen_at, r.updated_at) >= @online_since::timestamptz, false)::bool AS runtime_online
FROM squad sq
JOIN agent a ON a.id = sq.leader_id AND a.archived_at IS NULL AND a.runtime_id IS NOT NULL
JOIN agent_runtime r ON r.id = a.runtime_id
WHERE sq.workspace_id = @workspace_id AND sq.id = ANY(@squad_ids::uuid[]) AND sq.archived_at IS NULL
UNION ALL
SELECT NULL::uuid, a.id, 1,
    COALESCE(r.status = 'online' AND COALESCE(r.last_seen_at, r.updated_at) >= @online_since::timestamptz, false)::bool
FROM project p
JOIN agent a ON p.lead_type = 'agent' AND a.id = p.lead_id AND a.archived_at IS NULL AND a.runtime_id IS NOT NULL
JOIN agent_runtime r ON r.id = a.runtime_id
WHERE p.id = @project_id AND p.workspace_id = @workspace_id;

-- name: ListWatchRequestLeads :many
-- Who leads each request that ListWatchRequests returns. Keep the two equal.
SELECT DISTINCT ON (COALESCE(t.squad_id, t.usage_squad_id, a.home_squad_id, a.id)) t.issue_id::uuid AS issue_id, t.agent_id,
    COALESCE(t.squad_id, t.usage_squad_id, a.home_squad_id) AS squad_id
FROM agent_task_queue t
JOIN agent a ON a.id = t.agent_id
WHERE t.issue_id = ANY(@ids::uuid[]) AND t.is_leader_task
  AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')
  AND t.context->>'wakeup_system' IS DISTINCT FROM 'project_watch'
ORDER BY COALESCE(t.squad_id, t.usage_squad_id, a.home_squad_id, a.id), t.created_at DESC;

-- name: ListWatchLeadRuns :many
-- The unfinished runs of these agents in the project, and the runs the watch started since.
SELECT t.agent_id, t.squad_id, t.issue_id, t.created_at,
    (t.started_at IS NOT NULL)::bool AS begun,
    (t.status IN ('queued', 'dispatched', 'running', 'deferred', 'waiting_local_directory'))::bool AS unfinished,
    (t.context->>'wakeup_system' IS NOT DISTINCT FROM 'project_watch')::bool AS from_watch,
    EXISTS (SELECT 1 FROM budget_hold h WHERE h.task_id = t.id AND h.released_at IS NULL)::bool AS budget_held
FROM agent_task_queue t
JOIN issue i ON i.id = t.issue_id AND i.project_id = @project_id
WHERE t.agent_id = ANY(@agent_ids::uuid[])
  AND COALESCE(t.context->>'durable_kind', '') NOT IN ('verification', 'shadow')
  AND (t.status IN ('queued', 'dispatched', 'running', 'deferred', 'waiting_local_directory')
       OR (t.context->>'wakeup_system' = 'project_watch' AND t.created_at > @since::timestamptz));

-- name: ClaimWatchLeadWake :execrows
UPDATE project_watch_finding SET lead_wakes = @lead_wakes, last_wake_at = @now::timestamptz, last_task_id = @task_id
WHERE id = @id AND lead_wakes = @expected AND resolved_at IS NULL;

-- name: ListWatchFindingsByID :many
SELECT * FROM project_watch_finding WHERE id = ANY(@ids::uuid[]) AND resolved_at IS NULL ORDER BY first_seen_at, id;

-- name: CountWatchNotice :execrows
-- Records that a notice went out, unless another server sent one meanwhile.
UPDATE project_watch SET notified_at = @now::timestamptz, notify_count = @notify_count
WHERE project_id = @project_id AND notified_at IS NOT DISTINCT FROM sqlc.narg('expected')::timestamptz;

-- name: TellWatchFindings :exec
UPDATE project_watch_finding SET told_at = @now::timestamptz WHERE id = ANY(@ids::uuid[]);

-- name: ClearWatchNotice :execrows
UPDATE project_watch SET notified_at = NULL, notify_count = 0 WHERE project_id = @project_id AND notify_count > 0;

-- name: ArchiveWatchNotices :many
UPDATE inbox_item SET archived = true, snoozed_until = NULL, snoozed_at = NULL, returned_at = NULL
WHERE workspace_id = @workspace_id AND type = 'project_stalled' AND details->>'project_id' = @project_id::text AND archived = false
RETURNING recipient_type, recipient_id, issue_id;

-- name: ListWatchManagers :many
-- The owners first, then the admins.
SELECT user_id FROM member WHERE workspace_id = $1 AND role IN ('owner', 'admin')
ORDER BY (role = 'owner') DESC, created_at, user_id;
