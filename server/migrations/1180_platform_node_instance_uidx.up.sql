-- The node API addresses a node by its instance id.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_node_instance_uidx ON platform_node (instance_id);
