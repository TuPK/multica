-- name: HasPaidWorkspaceMembership :one
-- An account whose trial ended is unblocked by a paid plan on any workspace it
-- belongs to. Free and trialing subscriptions do not count; a workspace with no
-- subscription row is free.
SELECT EXISTS (
    SELECT 1
    FROM member m
    JOIN workspace_subscription s ON s.workspace_id = m.workspace_id
    WHERE m.user_id = $1
      AND s.plan_key <> 'free'
      AND s.status IN ('active', 'past_due')
)::boolean;

-- name: IsVerifiedBusinessWorkspace :one
-- Tenant administration of trials is limited to a verified business account.
SELECT EXISTS (
    SELECT 1
    FROM billing_profile
    WHERE workspace_id = $1
      AND account_kind = 'business'
      AND verified_at IS NOT NULL
)::boolean;
