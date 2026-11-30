-- Tenant membership of workspaces and users (spec R6 section 3c.10). A
-- workspace belongs to at most one tenant through its tenant_workspace link.
-- The platform writes the link here; Delegora's member rows are written only
-- through member requests.

-- name: LockWorkspaceTenantLink :one
-- The tenant a workspace is linked to, locking the link row for the rest of the
-- transaction. No rows when the workspace has no link.
SELECT tenant_id::text AS tenant_id
FROM tenant_workspace
WHERE workspace_id = $1
FOR UPDATE;

-- name: InsertWorkspaceTenantLink :exec
INSERT INTO tenant_workspace (workspace_id, tenant_id)
VALUES ($1, $2);

-- name: DeleteWorkspaceTenantLink :execrows
DELETE FROM tenant_workspace
WHERE workspace_id = $1;

-- name: TenantNameByID :one
SELECT name::text FROM tenant WHERE id = $1;

-- name: OtherTenantOfUser :one
-- The tenant, other than the given one, of a workspace the user is a member
-- of. No rows when the user belongs to no other tenant.
SELECT tw.tenant_id::text AS tenant_id, t.name::text AS tenant_name
FROM member m
JOIN tenant_workspace tw ON tw.workspace_id = m.workspace_id AND tw.tenant_id <> $2
JOIN tenant t ON t.id = tw.tenant_id
WHERE m.user_id = $1
ORDER BY tw.tenant_id
LIMIT 1;
