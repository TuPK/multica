-- Fleet: the managed machine of a workspace and the tokens it signs in with.
-- The fleet service owns both tables. token_hash is the SHA-256 of the token as
-- hex; no query reads or writes the token itself.

-- name: InsertPlatformNode :one
-- Inserts the workspace's node unless it already has one. No row comes back
-- when the workspace already has a node, so the caller reads that node.
INSERT INTO platform_node (workspace_id, owner_id, instance_id, name, status)
VALUES ($1, $2, $3, $4, 'pending')
ON CONFLICT (workspace_id) DO NOTHING
RETURNING *;

-- name: GetPlatformNodeByWorkspace :one
SELECT * FROM platform_node WHERE workspace_id = $1;

-- name: GetPlatformNodeByInstance :one
SELECT * FROM platform_node WHERE instance_id = $1;

-- name: ListPlatformNodesForUser :many
-- Nodes of the workspaces in which the user is an owner or admin. A
-- workspace_id narrows the list to one workspace.
SELECT n.* FROM platform_node n
JOIN member m ON m.workspace_id = n.workspace_id
WHERE m.user_id = $1
  AND m.role IN ('owner', 'admin')
  AND (sqlc.narg('workspace_id')::uuid IS NULL OR n.workspace_id = sqlc.narg('workspace_id')::uuid)
ORDER BY n.created_at DESC, n.id DESC
LIMIT $2 OFFSET $3;

-- name: SetPlatformNodeStatus :one
UPDATE platform_node
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeletePlatformNode :execrows
DELETE FROM platform_node WHERE id = $1;

-- name: InsertPlatformNodeToken :exec
INSERT INTO platform_node_token (node_id, token_hash, expires_at)
VALUES ($1, $2, $3);

-- name: VerifyPlatformNodeToken :one
-- One lookup by the unique token hash, joined to the node by its unique id.
SELECT n.id AS node_id, n.owner_id, n.workspace_id, n.instance_id,
       t.expires_at, t.revoked_at
FROM platform_node_token t
JOIN platform_node n ON n.id = t.node_id
WHERE t.token_hash = $1;

-- name: RevokePlatformNodeTokens :execrows
UPDATE platform_node_token
SET revoked_at = now()
WHERE node_id = $1 AND revoked_at IS NULL;

-- name: DeletePlatformNodeTokens :execrows
DELETE FROM platform_node_token WHERE node_id = $1;

-- name: ListPlatformNodes :many
-- Every node, for the lifecycle sweep. The fleet is a few hundred rows at most.
SELECT * FROM platform_node ORDER BY created_at, id;

-- name: TouchPlatformNode :exec
UPDATE platform_node SET last_active_at = $2, updated_at = now() WHERE id = $1;

-- name: GetPlatformNodeTokenExpiry :one
-- The latest expiry among the node's tokens that are not revoked. No row when
-- the node has no live token.
SELECT expires_at FROM platform_node_token
WHERE node_id = $1 AND revoked_at IS NULL
ORDER BY expires_at DESC
LIMIT 1;

-- name: CountActivePlatformNodes :one
-- Nodes that hold or are about to hold a running container.
SELECT count(*) FROM platform_node
WHERE status IN ('pending', 'launching', 'running', 'stopping');

-- name: GetWorkspaceOwnerID :one
-- The oldest owner of the workspace, who owns the node record.
SELECT user_id FROM member
WHERE workspace_id = $1 AND role = 'owner'
ORDER BY created_at, id
LIMIT 1;

-- name: GetPlatformNode :one
SELECT * FROM platform_node WHERE id = $1;
