CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS agent_lesson_pattern_uidx
    ON agent_lesson (workspace_id, agent_id, pattern_key);
