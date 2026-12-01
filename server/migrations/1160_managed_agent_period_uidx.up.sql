-- One snapshot per agent per period.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS managed_agent_period_uidx
    ON managed_agent_period (agent_id, period);
