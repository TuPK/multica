-- Model gateway usage: what each managed node used per UTC day, in micro-USD and
-- token counts. No query reads or writes request or response content.

-- name: AddPlatformModelUsage :exec
INSERT INTO platform_model_usage (workspace_id, node_id, usage_day, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_micro_usd)
VALUES ($1, $2, $3, 1, $4, $5, $6, $7, $8)
ON CONFLICT (workspace_id, usage_day, node_id) DO UPDATE SET
    requests = platform_model_usage.requests + 1,
    input_tokens = platform_model_usage.input_tokens + EXCLUDED.input_tokens,
    output_tokens = platform_model_usage.output_tokens + EXCLUDED.output_tokens,
    cache_read_tokens = platform_model_usage.cache_read_tokens + EXCLUDED.cache_read_tokens,
    cache_write_tokens = platform_model_usage.cache_write_tokens + EXCLUDED.cache_write_tokens,
    cost_micro_usd = platform_model_usage.cost_micro_usd + EXCLUDED.cost_micro_usd,
    updated_at = now();

-- name: SumPlatformModelUsageForWorkspace :one
-- The workspace's cost over the days from $2 (inclusive) to $3 (exclusive).
SELECT COALESCE(SUM(cost_micro_usd), 0)::bigint AS cost_micro_usd
FROM platform_model_usage
WHERE workspace_id = $1 AND usage_day >= $2 AND usage_day < $3;

-- name: SumPlatformModelUsageForDay :one
SELECT COALESCE(SUM(cost_micro_usd), 0)::bigint AS cost_micro_usd
FROM platform_model_usage
WHERE usage_day = $1;
