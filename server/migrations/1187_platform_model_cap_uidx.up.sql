-- One row per kind and workspace; the cap is set by an upsert on this index.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_model_cap_uidx ON platform_model_cap (kind, workspace_id);
