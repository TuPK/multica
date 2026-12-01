-- At most one pricing row per effective date.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS managed_agent_pricing_effective_uidx
    ON managed_agent_pricing (effective_from);
