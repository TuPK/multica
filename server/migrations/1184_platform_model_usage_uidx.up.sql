-- Usage is added to the one row of a workspace, day and node. The workspace comes first so the monthly sum is a range scan.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_model_usage_uidx ON platform_model_usage (workspace_id, usage_day, node_id);
