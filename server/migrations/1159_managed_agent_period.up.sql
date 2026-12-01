-- managed_agent_period: the profit snapshot of one agent for one UTC month
--. Closing a period writes the revenue and
-- model cost once; a closed period is not recomputed. infra_cost_vnd is typed in
-- by the operator and is NULL until then; profit_vnd and the margin stay NULL
-- until it is set. No foreign keys.
CREATE TABLE IF NOT EXISTS managed_agent_period (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    period text NOT NULL,
    revenue_vnd bigint NOT NULL DEFAULT 0,
    model_cost_vnd bigint NOT NULL DEFAULT 0,
    infra_cost_vnd bigint CHECK (infra_cost_vnd IS NULL OR infra_cost_vnd >= 0),
    profit_vnd bigint,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    closed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
