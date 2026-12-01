-- name: ExtendUserTrials :many
-- Adds days to the trial of each account that has one, counting from now when
-- the trial already ended (the same rule as the server's extension endpoint).
-- Accounts without a trial are not changed. Returns the accounts it moved.
UPDATE "user" SET
    trial_ends_at = GREATEST(trial_ends_at, now()) + make_interval(days => sqlc.arg(days)::int),
    updated_at = now()
WHERE id = ANY(sqlc.arg(user_ids)::uuid[]) AND trial_ends_at IS NOT NULL
RETURNING id, trial_ends_at;
