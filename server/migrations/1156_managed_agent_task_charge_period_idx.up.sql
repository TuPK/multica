-- Sums the charges of one agent in one period when the period closes.
CREATE INDEX CONCURRENTLY IF NOT EXISTS managed_agent_task_charge_period_idx
    ON managed_agent_task_charge (agent_id, period);
