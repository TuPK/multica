-- A short number names one notice for one person in one workspace. Leading workspace_id,
-- this also serves the sweep when a workspace is deleted.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS job_notice_delivery_ref_uidx ON job_notice_delivery (workspace_id, user_id, ref_number);
