CREATE INDEX CONCURRENTLY IF NOT EXISTS agent_lesson_unpublished_idx
    ON agent_lesson (first_seen_at) WHERE published_at IS NULL;
