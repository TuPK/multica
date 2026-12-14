-- name: ListAgentEvolutionWeeks :many
-- Settled outcomes of one agent per week (the week starts on Monday), from since on.
-- Superseded outcomes are excluded: a redone issue counts once, by its current outcome.
SELECT
    date_trunc('week', wo.settled_at)::timestamptz AS week_start,
    count(*)::bigint AS settled,
    count(*) FILTER (WHERE wo.verdict = 'pass')::bigint AS n_pass,
    count(*) FILTER (WHERE wo.verdict = 'partial')::bigint AS n_partial,
    count(*) FILTER (WHERE wo.verdict = 'fail')::bigint AS n_fail,
    count(*) FILTER (WHERE wo.verdict = 'unverified')::bigint AS n_unverified,
    coalesce(avg(wo.cost_micros), 0)::float8 AS avg_cost_micros
FROM work_outcome wo
WHERE wo.workspace_id = sqlc.arg(workspace_id)
  AND wo.agent_id = sqlc.arg(agent_id)
  AND wo.superseded_by IS NULL
  AND wo.settled_at IS NOT NULL
  AND wo.settled_at >= sqlc.arg(since)
GROUP BY 1
ORDER BY 1;

-- name: ListAgentEvolutionProjects :many
-- Settled outcomes of one agent per project, newest project first. An issue with no project
-- is listed under no project (project_id NULL).
SELECT
    i.project_id,
    coalesce(p.title, '')::text AS project_title,
    count(*)::bigint AS settled,
    count(*) FILTER (WHERE wo.verdict = 'pass')::bigint AS n_pass,
    count(*) FILTER (WHERE wo.verdict = 'partial')::bigint AS n_partial,
    count(*) FILTER (WHERE wo.verdict = 'fail')::bigint AS n_fail,
    count(*) FILTER (WHERE wo.verdict = 'unverified')::bigint AS n_unverified,
    min(wo.settled_at)::timestamptz AS first_settled_at,
    max(wo.settled_at)::timestamptz AS last_settled_at
FROM work_outcome wo
JOIN issue i ON i.id = wo.issue_id
LEFT JOIN project p ON p.id = i.project_id
WHERE wo.workspace_id = sqlc.arg(workspace_id)
  AND wo.agent_id = sqlc.arg(agent_id)
  AND wo.superseded_by IS NULL
  AND wo.settled_at IS NOT NULL
  AND wo.settled_at >= sqlc.arg(since)
GROUP BY i.project_id, p.title
ORDER BY max(wo.settled_at) DESC;

-- name: ListAgentEvolutionWorks :many
-- The newest settled works of one agent, one row each, with the issue they were for. Superseded
-- outcomes are excluded, as in the other evolution queries.
SELECT
    wo.id AS outcome_id,
    wo.issue_id,
    i.title AS issue_title,
    wo.verdict,
    wo.cost_micros::bigint AS cost_micros,
    wo.settled_at::timestamptz AS settled_at
FROM work_outcome wo
JOIN issue i ON i.id = wo.issue_id
WHERE wo.workspace_id = sqlc.arg(workspace_id)
  AND wo.agent_id = sqlc.arg(agent_id)
  AND wo.superseded_by IS NULL
  AND wo.settled_at IS NOT NULL
  AND wo.settled_at >= sqlc.arg(since)
ORDER BY wo.settled_at DESC
LIMIT sqlc.arg(row_limit);
