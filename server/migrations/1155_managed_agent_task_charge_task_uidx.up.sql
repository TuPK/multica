-- One charge per task: a repeated write for the same task finds the row and adds
-- nothing.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS managed_agent_task_charge_task_uidx
    ON managed_agent_task_charge (task_id);
