CREATE INDEX CONCURRENTLY IF NOT EXISTS work_step_agent_completed_idx
    ON work_step (workspace_id, agent_id, completed_at);
