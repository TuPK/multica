-- The id is what a token row names its node by.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_node_id_uidx ON platform_node (id);
