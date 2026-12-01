-- Managed agents. The
-- Delegora server writes the managed_agent row when an operator creates the
-- agent; the platform reads it, joins the workspace for its name, and writes
-- only the free task cap and the status. No content table is read (isolation
-- rule I6).

-- name: ListManagedAgents :many
-- Newest first. A workspace_id narrows the list to one workspace.
SELECT m.agent_id, m.workspace_id, w.name AS workspace_name, m.runtime_id,
       m.billing_mode, m.status, m.free_task_cap, m.metered_from, m.created_at
FROM managed_agent m
JOIN workspace w ON w.id = m.workspace_id
WHERE sqlc.narg('workspace_id')::uuid IS NULL
   OR m.workspace_id = sqlc.narg('workspace_id')::uuid
ORDER BY m.created_at DESC, m.agent_id DESC;

-- name: GetManagedAgentByAgentID :one
SELECT m.agent_id, m.workspace_id, w.name AS workspace_name, m.runtime_id,
       m.billing_mode, m.status, m.free_task_cap, m.metered_from, m.created_at
FROM managed_agent m
JOIN workspace w ON w.id = m.workspace_id
WHERE m.agent_id = $1;

-- name: LockManagedAgentByAgentID :one
-- Reads the row for a change and holds its lock until the transaction ends.
SELECT m.agent_id, m.workspace_id, w.name AS workspace_name, m.runtime_id,
       m.billing_mode, m.status, m.free_task_cap, m.metered_from, m.created_at
FROM managed_agent m
JOIN workspace w ON w.id = m.workspace_id
WHERE m.agent_id = $1
FOR UPDATE OF m;

-- name: SetManagedAgentFreeTaskCap :execrows
UPDATE managed_agent
SET free_task_cap = $2, updated_at = now()
WHERE agent_id = $1;

-- name: SetManagedAgentStatus :execrows
UPDATE managed_agent
SET status = $2, updated_at = now()
WHERE agent_id = $1;

-- Pricing. A row is never
-- edited or deleted. The state is computed when a row is read, from its
-- effective_from and the current time.

-- name: ListManagedAgentPricing :many
-- Newest effective date first.
SELECT id, effective_from, fx_vnd_per_usd, k, floor_vnd, monthly_fee_vnd, notice_days, created_at
FROM managed_agent_pricing
ORDER BY effective_from DESC, id DESC;

-- name: InsertManagedAgentPricing :one
-- No row is returned when a row with the same effective_from exists already.
INSERT INTO managed_agent_pricing (effective_from, fx_vnd_per_usd, k, floor_vnd, monthly_fee_vnd, notice_days, state)
VALUES (sqlc.arg('effective_from'), sqlc.narg('fx_vnd_per_usd'), sqlc.narg('k'), sqlc.narg('floor_vnd'),
        sqlc.narg('monthly_fee_vnd'), sqlc.narg('notice_days'), sqlc.arg('state'))
ON CONFLICT (effective_from) DO NOTHING
RETURNING id, effective_from, fx_vnd_per_usd, k, floor_vnd, monthly_fee_vnd, notice_days, created_at;

-- name: GetManagedAgentPricingAt :one
-- The row in force at a moment: the latest effective_from not after it.
SELECT id, effective_from, fx_vnd_per_usd, k, floor_vnd, monthly_fee_vnd, notice_days, created_at
FROM managed_agent_pricing
WHERE effective_from <= $1
ORDER BY effective_from DESC
LIMIT 1;

-- Metering switch.

-- name: SetManagedAgentMetering :execrows
UPDATE managed_agent
SET billing_mode = 'metered', metered_from = $2, updated_at = now()
WHERE agent_id = $1;

-- name: ClaimManagedAgentMeteringNotice :execrows
-- Sets the notice time once. One affected row means this call sends the notice.
UPDATE managed_agent
SET metered_notice_sent_at = now(), updated_at = now()
WHERE agent_id = $1 AND metered_notice_sent_at IS NULL;

-- Profit report.

-- name: SumManagedAgentTaskCharges :one
-- The charges of one agent in one UTC month. The server writes one row per task.
SELECT COUNT(*)::bigint AS charges,
       COALESCE(SUM(rated_vnd), 0)::bigint AS revenue_vnd,
       COALESCE(SUM(c_vnd), 0)::bigint AS model_cost_vnd
FROM managed_agent_task_charge
WHERE agent_id = $1 AND period = $2;

-- name: GetManagedAgentPeriod :one
SELECT agent_id, workspace_id, period, revenue_vnd, model_cost_vnd, infra_cost_vnd, profit_vnd, status
FROM managed_agent_period
WHERE agent_id = $1 AND period = $2;

-- name: GetManagedAgentPeriodForUpdate :one
-- Locks the period row until the transaction ends, for a close.
SELECT agent_id, workspace_id, period, revenue_vnd, model_cost_vnd, infra_cost_vnd, profit_vnd, status
FROM managed_agent_period
WHERE agent_id = $1 AND period = $2
FOR UPDATE;

-- name: UpsertManagedAgentPeriodInfra :execrows
-- Keeps the infra cost of an open period. A closed period matches nothing, so
-- zero rows means the period is closed.
INSERT INTO managed_agent_period (agent_id, workspace_id, period, infra_cost_vnd, status, updated_at)
VALUES (sqlc.arg('agent_id'), sqlc.arg('workspace_id'), sqlc.arg('period'), sqlc.arg('infra_cost_vnd')::bigint, 'open', now())
ON CONFLICT (agent_id, period) DO UPDATE
SET infra_cost_vnd = EXCLUDED.infra_cost_vnd, updated_at = now()
WHERE managed_agent_period.status = 'open';

-- name: CloseManagedAgentPeriod :execrows
-- Writes the closed snapshot. An open row that already holds an infra cost is
-- closed by the same statement. A closed row matches nothing, so a second close
-- writes nothing.
INSERT INTO managed_agent_period (agent_id, workspace_id, period, revenue_vnd, model_cost_vnd,
                                  infra_cost_vnd, profit_vnd, status, closed_at, updated_at)
VALUES (sqlc.arg('agent_id'), sqlc.arg('workspace_id'), sqlc.arg('period'), sqlc.arg('revenue_vnd')::bigint,
        sqlc.arg('model_cost_vnd')::bigint, sqlc.narg('infra_cost_vnd')::bigint, sqlc.narg('profit_vnd')::bigint,
        'closed', now(), now())
ON CONFLICT (agent_id, period) DO UPDATE
SET revenue_vnd = EXCLUDED.revenue_vnd,
    model_cost_vnd = EXCLUDED.model_cost_vnd,
    infra_cost_vnd = EXCLUDED.infra_cost_vnd,
    profit_vnd = EXCLUDED.profit_vnd,
    status = 'closed',
    closed_at = now(),
    updated_at = now()
WHERE managed_agent_period.status = 'open';
