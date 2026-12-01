-- managed_agent_task_charge: the charge of one finished task of a metered managed
-- agent. One row per task, enforced by the
-- unique index in migration 1153. Values are fixed when the charge is written:
-- c_vnd and rated_vnd keep the exchange rate and multiplier in force at task end.
-- outcome is succeeded or failed; a failed task has rated_vnd = 0 but keeps its
-- model cost. No foreign keys.
CREATE TABLE IF NOT EXISTS managed_agent_task_charge (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    period text NOT NULL,
    c_usd_ticks bigint NOT NULL CHECK (c_usd_ticks >= 0),
    c_vnd bigint NOT NULL CHECK (c_vnd >= 0),
    rated_vnd bigint NOT NULL CHECK (rated_vnd >= 0),
    outcome text NOT NULL CHECK (outcome IN ('succeeded', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now()
);
