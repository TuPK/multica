-- A workspace has at most one node.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_node_workspace_uidx ON platform_node (workspace_id);
