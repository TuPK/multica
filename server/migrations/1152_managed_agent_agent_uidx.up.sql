-- One managed row per agent.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS managed_agent_agent_uidx
    ON managed_agent (agent_id);
