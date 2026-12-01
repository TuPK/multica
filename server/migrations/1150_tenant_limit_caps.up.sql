-- The limits the platform grants a tenant (floors and rooms): the most a tenant
-- admin may set on one of the tenant's workspaces. A key is one granted value; a
-- gate without a key has no grant, so a tenant admin cannot set it. No foreign
-- keys and no index: the column is read with the tenant row.
ALTER TABLE tenant ADD COLUMN IF NOT EXISTS limit_caps jsonb NOT NULL DEFAULT '{}'::jsonb;
