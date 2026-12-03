-- platform_node: the one managed machine of a workspace, and platform_node_token: the
-- tokens that machine signs in with. The platform's fleet service owns both tables.
-- No primary keys and no foreign keys: the unique indexes are migrations 1178 to 1181 and
-- the index on node_id is 1182. The workspace, the owner and the node are validated by the
-- platform. instance_id names the machine for the driver (the container name).
-- token_hash is the SHA-256 of the token as lower-case hex; the token itself is never stored.
CREATE TABLE IF NOT EXISTS platform_node (
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    instance_id text NOT NULL,
    name text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('pending', 'launching', 'running', 'stopping', 'stopped', 'failed', 'terminating')),
    last_active_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform_node_token (
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    node_id uuid NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
