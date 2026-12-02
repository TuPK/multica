-- name: ListNotifications :many
-- One recipient's notices, newest first.
SELECT id, recipient_user_id, kind, source_id, title, destination, read_at, created_at
FROM platform_notification
WHERE recipient_user_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: CountUnreadNotifications :one
SELECT count(*) FROM platform_notification
WHERE recipient_user_id = $1 AND read_at IS NULL;

-- name: MarkNotificationRead :execrows
-- Keeps the first read time. Matches nothing when the notice is not the recipient's.
UPDATE platform_notification
SET read_at = COALESCE(read_at, now())
WHERE id = $1 AND recipient_user_id = $2;

-- name: MarkAllNotificationsRead :execrows
UPDATE platform_notification
SET read_at = now()
WHERE recipient_user_id = $1 AND read_at IS NULL;

-- name: NotifySignupApprovalsPending :execrows
-- One notice per active staff member whose role is in roles, for each signup
-- account that waits for a decision. A recipient who already has the notice is skipped.
WITH recipients AS (
    SELECT s.user_id FROM platform_staff s
    LEFT JOIN platform_account pa ON pa.user_id = s.user_id
    WHERE s.revoked_at IS NULL
      AND COALESCE(pa.status, 'active') = 'active'
      AND s.role = ANY(sqlc.arg('roles')::text[])
)
INSERT INTO platform_notification (id, recipient_user_id, kind, source_id, title, destination, created_at)
SELECT gen_random_uuid(), r.user_id, sqlc.arg('kind')::text, u.id::text, sqlc.arg('title')::text, sqlc.arg('destination')::text, now()
FROM "user" u
CROSS JOIN recipients r
WHERE u.approval_status = 'pending'
ON CONFLICT (recipient_user_id, kind, source_id) DO NOTHING;

-- name: NotifyPaymentNoticesNeedReview :execrows
-- As NotifySignupApprovalsPending, for bank transfer notices that need review.
WITH recipients AS (
    SELECT s.user_id FROM platform_staff s
    LEFT JOIN platform_account pa ON pa.user_id = s.user_id
    WHERE s.revoked_at IS NULL
      AND COALESCE(pa.status, 'active') = 'active'
      AND s.role = ANY(sqlc.arg('roles')::text[])
)
INSERT INTO platform_notification (id, recipient_user_id, kind, source_id, title, destination, created_at)
SELECT gen_random_uuid(), r.user_id, sqlc.arg('kind')::text, n.id::text, sqlc.arg('title')::text, sqlc.arg('destination')::text, now()
FROM payment_notice n
CROSS JOIN recipients r
WHERE n.state = 'needs_review'
ON CONFLICT (recipient_user_id, kind, source_id) DO NOTHING;

-- name: NotifyQuotaRequestsPending :execrows
-- As NotifySignupApprovalsPending, for quota requests that wait for a decision.
WITH recipients AS (
    SELECT s.user_id FROM platform_staff s
    LEFT JOIN platform_account pa ON pa.user_id = s.user_id
    WHERE s.revoked_at IS NULL
      AND COALESCE(pa.status, 'active') = 'active'
      AND s.role = ANY(sqlc.arg('roles')::text[])
)
INSERT INTO platform_notification (id, recipient_user_id, kind, source_id, title, destination, created_at)
SELECT gen_random_uuid(), r.user_id, sqlc.arg('kind')::text, q.id::text, sqlc.arg('title')::text, sqlc.arg('destination')::text, now()
FROM quota_request q
CROSS JOIN recipients r
WHERE q.state = 'pending'
ON CONFLICT (recipient_user_id, kind, source_id) DO NOTHING;

-- name: NotifyDeletionApprovalsAwaiting :execrows
-- As NotifySignupApprovalsPending, for immediate deletions that wait for a second approval.
WITH recipients AS (
    SELECT s.user_id FROM platform_staff s
    LEFT JOIN platform_account pa ON pa.user_id = s.user_id
    WHERE s.revoked_at IS NULL
      AND COALESCE(pa.status, 'active') = 'active'
      AND s.role = ANY(sqlc.arg('roles')::text[])
)
INSERT INTO platform_notification (id, recipient_user_id, kind, source_id, title, destination, created_at)
SELECT gen_random_uuid(), r.user_id, sqlc.arg('kind')::text, d.id::text, sqlc.arg('title')::text, sqlc.arg('destination')::text, now()
FROM platform_deletion_request d
CROSS JOIN recipients r
WHERE d.state = 'awaiting_approval'
ON CONFLICT (recipient_user_id, kind, source_id) DO NOTHING;
