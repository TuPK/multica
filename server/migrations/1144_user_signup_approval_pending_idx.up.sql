-- The operator queue reads pending accounts oldest first.
CREATE INDEX CONCURRENTLY IF NOT EXISTS user_signup_approval_pending_idx
    ON "user" (created_at, id) WHERE approval_status = 'pending';
