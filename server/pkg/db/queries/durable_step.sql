-- name: ListCompletedTasksForSteps :many
-- Completed agent tasks after a (completed_at, id) cursor, oldest first. The issue supplies the
-- workspace, project and squad assignment; durable_kind marks a verification run.
SELECT
    t.id AS task_id,
    t.issue_id,
    t.agent_id,
    t.completed_at::timestamptz AS completed_at,
    i.workspace_id,
    i.project_id,
    CASE WHEN i.assignee_type = 'squad' THEN i.assignee_id ELSE NULL::uuid END AS squad_id,
    a.name AS agent_name,
    COALESCE(t.context->>'durable_kind', '')::text AS durable_kind
FROM agent_task_queue t
JOIN issue i ON i.id = t.issue_id
JOIN agent a ON a.id = t.agent_id
WHERE t.status = 'completed'
  AND t.completed_at IS NOT NULL
  AND (sqlc.narg(after_at)::timestamptz IS NULL
       OR (t.completed_at, t.id) > (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY t.completed_at, t.id
LIMIT sqlc.arg(row_limit);

-- name: SumTaskUsageTokens :one
-- Input and output tokens of one task across providers and models; zero when it reported none.
SELECT
    COALESCE(SUM(input_tokens), 0)::bigint AS tokens_in,
    COALESCE(SUM(output_tokens), 0)::bigint AS tokens_out
FROM task_usage
WHERE task_id = $1;

-- name: InsertWorkStepIfAbsent :execrows
-- One step per task. A task already recorded is left as it is, so a re-run writes nothing.
INSERT INTO work_step (
    id, workspace_id, issue_id, task_id, agent_id, squad_id, project_id,
    stage, kind, tokens_in, tokens_out, completed_at
) VALUES (
    @id, @workspace_id, @issue_id, @task_id, @agent_id, sqlc.narg('squad_id'), sqlc.narg('project_id'),
    @stage, @kind, @tokens_in, @tokens_out, @completed_at
)
ON CONFLICT (task_id) DO NOTHING;
