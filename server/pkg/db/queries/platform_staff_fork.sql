-- name: IsPlatformStaff :one
SELECT EXISTS (
    SELECT 1
    FROM platform_staff
    WHERE user_id = $1 AND revoked_at IS NULL
)::boolean;

-- name: IsPlatformSystemAdmin :one
SELECT EXISTS (
    SELECT 1
    FROM platform_staff
    WHERE user_id = $1 AND role = 'system_admin' AND revoked_at IS NULL
)::boolean;
