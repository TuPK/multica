-- name: CreateManagedAgent :one
-- The operator's create route writes the row once the agent exists. The billing
-- columns start at their migration defaults (free, active).
INSERT INTO managed_agent (workspace_id, agent_id, runtime_id, free_task_cap, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetManagedAgentByAgentID :one
SELECT * FROM managed_agent
WHERE agent_id = $1;

-- name: UpdateManagedAgentRuntime :exec
-- The operator moves a managed agent to another runtime. UpdateAgent calls it in
-- the transaction that moves the agent, so the two rows never disagree.
UPDATE managed_agent SET runtime_id = $2, updated_at = now() WHERE agent_id = $1;

-- name: ListManagedAgentRefsByWorkspace :many
-- The agents and runtimes of a workspace that are managed. The member view
-- redacts exactly these.
SELECT agent_id, runtime_id, billing_mode, status, free_task_cap, metered_from
FROM managed_agent
WHERE workspace_id = $1;

-- name: GetManagedAgentPricingAt :one
-- The pricing row in force at a moment: the latest effective_from not after it.
-- Rows are never edited, so a charge keeps the values in force when its task ended.
SELECT * FROM managed_agent_pricing
WHERE effective_from <= @at
ORDER BY effective_from DESC
LIMIT 1;

-- name: ListManagedTasksAwaitingCharge :many
-- Terminal tasks of metered managed agents that have no charge row yet. A task
-- counts only from the metering start. unpriced_rows counts usage rows with no
-- provider cost; the caller does not charge a task that has any. Tasks that can be
-- charged come first, oldest first, so a backlog of tasks that wait for a price
-- or for pricing cannot use up the LIMIT and starve the rest.
SELECT atq.id AS task_id,
       atq.agent_id,
       ma.workspace_id,
       atq.status,
       atq.completed_at,
       (SELECT COALESCE(SUM(tu.cost_usd_ticks), 0)::bigint
          FROM task_usage tu WHERE tu.task_id = atq.id) AS cost_usd_ticks,
       (SELECT COUNT(*)::bigint
          FROM task_usage tu WHERE tu.task_id = atq.id AND tu.cost_usd_ticks IS NULL) AS unpriced_rows
FROM agent_task_queue atq
JOIN managed_agent ma ON ma.agent_id = atq.agent_id
WHERE atq.status IN ('completed', 'failed')
  AND atq.completed_at IS NOT NULL
  AND ma.billing_mode = 'metered'
  AND ma.metered_from IS NOT NULL
  AND atq.created_at >= ma.metered_from
  AND NOT EXISTS (SELECT 1 FROM managed_agent_task_charge c WHERE c.task_id = atq.id)
ORDER BY
       (SELECT COUNT(*) FROM task_usage tu WHERE tu.task_id = atq.id AND tu.cost_usd_ticks IS NULL) > 0,
       NOT EXISTS (SELECT 1 FROM managed_agent_pricing p WHERE p.effective_from <= atq.completed_at),
       atq.completed_at, atq.id
LIMIT @max_rows;

-- name: InsertManagedAgentTaskCharge :execrows
-- One charge per task. A repeated write for the same task adds no row.
INSERT INTO managed_agent_task_charge (task_id, workspace_id, agent_id, period, c_usd_ticks, c_vnd, rated_vnd, outcome)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (task_id) DO NOTHING;
