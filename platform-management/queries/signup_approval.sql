-- Operator queue for accounts created by public signup (see signupapproval).
-- The user table is Delegora's; platform management reads and decides only
-- approval_status and its decision columns.

-- name: ListSignupApprovalQueue :many
SELECT id, email, name, approval_status, created_at, approval_decided_at, approval_decided_by
FROM "user"
WHERE approval_status = 'pending'
ORDER BY created_at, id
LIMIT $1;

-- name: LockSignupApprovalUser :one
SELECT id, email, name, approval_status, created_at, approval_decided_at, approval_decided_by
FROM "user"
WHERE id = $1
FOR UPDATE;

-- name: DecideSignupApprovalUser :one
UPDATE "user"
SET approval_status = $2,
    approval_decided_at = now(),
    approval_decided_by = $3,
    updated_at = now()
WHERE id = $1 AND approval_status = 'pending'
RETURNING id, email, name, approval_status, created_at, approval_decided_at, approval_decided_by;
