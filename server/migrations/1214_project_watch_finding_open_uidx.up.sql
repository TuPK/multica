CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS project_watch_finding_open_uidx ON project_watch_finding (issue_id) WHERE resolved_at IS NULL;
