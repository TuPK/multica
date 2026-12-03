-- Verify finds a token by its hash with one lookup.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_node_token_hash_uidx ON platform_node_token (token_hash);
