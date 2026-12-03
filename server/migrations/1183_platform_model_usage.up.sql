-- platform_model_usage: what the model gateway metered for one managed node on one UTC day.
-- One row per workspace, usage day and node; the gateway adds to it. Token counts and the cost
-- in micro-USD (1 000 000 = one US dollar) only: no request or response content is stored.
-- No primary key and no foreign keys: the unique index is migration 1184 and the index on
-- usage_day is 1185. The workspace and the node are validated by the platform.
CREATE TABLE IF NOT EXISTS platform_model_usage (
    workspace_id uuid NOT NULL,
    node_id uuid NOT NULL,
    usage_day date NOT NULL,
    requests bigint NOT NULL DEFAULT 0,
    input_tokens bigint NOT NULL DEFAULT 0,
    output_tokens bigint NOT NULL DEFAULT 0,
    cache_read_tokens bigint NOT NULL DEFAULT 0,
    cache_write_tokens bigint NOT NULL DEFAULT 0,
    cost_micro_usd bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
