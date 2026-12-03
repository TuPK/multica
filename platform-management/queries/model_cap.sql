-- Model gateway caps: the spending limits the console sets, in micro-USD. A kind with no
-- row is not configured. workspace_id is the nil UUID for every kind but workspace_monthly.

-- name: ListPlatformModelCapsForWorkspace :many
-- The caps that apply to one workspace: the global one, the default, and the workspace's own.
SELECT kind, workspace_id, cap_micro_usd
FROM platform_model_cap
WHERE kind IN ('global_daily', 'workspace_monthly_default')
   OR (kind = 'workspace_monthly' AND workspace_id = $1);

-- name: ListPlatformModelCaps :many
SELECT kind, workspace_id, cap_micro_usd, updated_at
FROM platform_model_cap
ORDER BY kind, workspace_id;

-- name: LockPlatformModelCap :one
-- The current value of one cap, locked until the transaction ends.
SELECT cap_micro_usd FROM platform_model_cap WHERE kind = $1 AND workspace_id = $2 FOR UPDATE;

-- name: UpsertPlatformModelCap :exec
INSERT INTO platform_model_cap (kind, workspace_id, cap_micro_usd)
VALUES ($1, $2, $3)
ON CONFLICT (kind, workspace_id) DO UPDATE SET cap_micro_usd = EXCLUDED.cap_micro_usd, updated_at = now();

-- name: SumPlatformModelUsageByWorkspace :many
-- The cost of every workspace over the days from $1 (inclusive) to $2 (exclusive).
SELECT workspace_id, SUM(cost_micro_usd)::bigint AS cost_micro_usd
FROM platform_model_usage
WHERE usage_day >= $1 AND usage_day < $2
GROUP BY workspace_id;
