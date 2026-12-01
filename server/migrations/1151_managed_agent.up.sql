-- managed_agent: the operator's extension of an agent that lives in a customer
-- workspace. One row per managed agent, keyed to
-- the agent row by agent_id. No foreign keys: the agent, runtime and workspace
-- relations are checked in application code.
--
-- free_task_cap is the monthly task allowance of a free managed agent. It has no
-- default: the operator sets it on creation. billing_mode and status start
-- as free and active. metered_from is NULL while the agent is free; it is the
-- instant metering starts once the customer has been notified.
CREATE TABLE IF NOT EXISTS managed_agent (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    runtime_id uuid NOT NULL,
    billing_mode text NOT NULL DEFAULT 'free' CHECK (billing_mode IN ('free', 'metered')),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused')),
    free_task_cap integer NOT NULL CHECK (free_task_cap >= 0),
    metered_from timestamptz,
    metered_notice_sent_at timestamptz,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
