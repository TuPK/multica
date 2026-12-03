-- Revoking a node's tokens reads them by node.
CREATE INDEX CONCURRENTLY IF NOT EXISTS platform_node_token_node_idx ON platform_node_token (node_id);
