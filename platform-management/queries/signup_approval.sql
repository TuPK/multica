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

-- name: GetSignupApprovalNoticeInfo :one
SELECT
    COALESCE(u.language, '')::text AS language,
    u.trial_ends_at,
    COALESCE(ws_info.plan_key, 'free')::text AS plan_key,
    COALESCE(
        NULLIF(ws_info.plan_name, ''),
        (SELECT p.name FROM plan p WHERE p.key = COALESCE(ws_info.plan_key, 'free') LIMIT 1),
        ''
    )::text AS plan_name,
    COALESCE(ws_info.account_kind, 'individual')::text AS account_kind
FROM "user" u
LEFT JOIN LATERAL (
    SELECT
        COALESCE(ws.plan_key, 'free')::text AS plan_key,
        COALESCE(p.name, '')::text AS plan_name,
        COALESCE(bp.account_kind, 'individual')::text AS account_kind
    FROM member m
    LEFT JOIN workspace_subscription ws ON ws.workspace_id = m.workspace_id
    LEFT JOIN plan p ON p.key = COALESCE(ws.plan_key, 'free')
    LEFT JOIN billing_profile bp ON bp.workspace_id = m.workspace_id
    WHERE m.user_id = u.id
    ORDER BY COALESCE(p.sort, 0) DESC, CASE WHEN bp.account_kind = 'business' THEN 1 ELSE 0 END DESC, m.created_at, m.id
    LIMIT 1
) ws_info ON true
WHERE u.id = $1;
