-- name: InsertMemberCredential :one
INSERT INTO member_credential (id, workspace_id, user_id, kind, number, issuer, valid_until, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetMemberCredentialInWorkspace :one
SELECT * FROM member_credential
WHERE id = $1 AND workspace_id = $2;

-- name: LockMemberCredentialInWorkspace :one
SELECT * FROM member_credential
WHERE id = $1 AND workspace_id = $2
FOR UPDATE;

-- name: ListMemberCredentialsInWorkspace :many
SELECT * FROM member_credential
WHERE workspace_id = $1
ORDER BY created_at DESC, id DESC;

-- name: ListMemberCredentialsOfUser :many
SELECT * FROM member_credential
WHERE workspace_id = $1 AND user_id = $2
ORDER BY created_at DESC, id DESC;

-- name: ConfirmMemberCredential :one
UPDATE member_credential
SET confirmed_by = $3, confirmed_at = $4
WHERE id = $1 AND workspace_id = $2
RETURNING *;

-- name: RevokeMemberCredential :one
UPDATE member_credential
SET revoked_at = $3
WHERE id = $1 AND workspace_id = $2
RETURNING *;
