-- One preference per person and workspace; saving it is an upsert on this index.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS job_notice_preference_uidx ON job_notice_preference (workspace_id, user_id);
