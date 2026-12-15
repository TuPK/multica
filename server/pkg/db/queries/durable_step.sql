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

-- name: ListWorkStepVerdictsForIssue :many
-- Verdicts already recorded on the work steps of one issue. Only pass and fail count; a step with
-- no verdict yet is left out.
SELECT verdict
FROM work_step
WHERE workspace_id = @workspace_id
  AND issue_id = @issue_id
  AND kind = 'work'
  AND verdict IN ('pass', 'fail');

-- name: UpsertWorkGate :one
-- The gate result of one run. A run may record again while it is still working; the last one wins.
INSERT INTO work_gate (id, workspace_id, issue_id, task_id, agent_id, result, reason_codes, note)
VALUES (@id, @workspace_id, @issue_id, @task_id, @agent_id, @result, @reason_codes, @note)
ON CONFLICT (task_id) DO UPDATE SET
    result = EXCLUDED.result,
    reason_codes = EXCLUDED.reason_codes,
    note = EXCLUDED.note,
    updated_at = now()
RETURNING *;

-- name: ListWorkGatesForIssue :many
-- The gate results of one issue, oldest first.
SELECT * FROM work_gate
WHERE workspace_id = @workspace_id AND issue_id = @issue_id
ORDER BY created_at, id;

-- name: ListStepFactsForIssue :many
-- The work steps of one issue, oldest first, with the gate result of each run when it recorded one.
SELECT
    s.task_id,
    s.agent_id,
    s.stage,
    s.kind,
    s.completed_at::timestamptz AS completed_at,
    COALESCE(g.result, '')::text AS gate_result,
    COALESCE(g.reason_codes, '{}')::text[] AS gate_codes
FROM work_step s
LEFT JOIN work_gate g ON g.task_id = s.task_id
WHERE s.workspace_id = @workspace_id AND s.issue_id = @issue_id
ORDER BY s.completed_at, s.task_id;

-- name: ListIssueStatusHistory :many
-- The status changes of one issue, oldest first. The first row has no "from" status.
SELECT
    COALESCE(from_status_key, '')::text AS from_status_key,
    to_status_key,
    created_at::timestamptz AS created_at
FROM issue_status_transition
WHERE workspace_id = @workspace_id AND issue_id = @issue_id
ORDER BY seq;

-- name: UpdateWorkStepVerdict :execrows
-- Stores the derived verdict of one work step. Verification runs carry none.
UPDATE work_step
SET verdict = @verdict, reason_codes = @reason_codes
WHERE workspace_id = @workspace_id AND task_id = @task_id AND kind = 'work';

-- name: ListAgentWorkSteps :many
-- The work steps of one agent since a time, oldest first, with the project each was in. Steps of a
-- verification run are left out. A step with no verdict yet is returned with an empty verdict.
SELECT
    s.issue_id,
    s.project_id,
    COALESCE(p.title, '')::text AS project_title,
    s.verdict,
    COALESCE(s.reason_codes, '{}')::text[] AS reason_codes,
    s.tokens_in,
    s.tokens_out,
    s.completed_at::timestamptz AS completed_at
FROM work_step s
LEFT JOIN project p ON p.id = s.project_id
WHERE s.workspace_id = @workspace_id
  AND s.agent_id = @agent_id
  AND s.kind = 'work'
  AND s.completed_at >= @since
ORDER BY s.completed_at, s.task_id;
