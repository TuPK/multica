-- name: ExtendUserTrials :many
-- Sets each listed account's trial end to days from now when it has no trial,
-- and adds days to the current trial otherwise. The base is the later of the
-- current end and now, so an expired trial starts again from the extension.
-- GREATEST skips NULL, so an account with no trial starts from now().
-- Returns the accounts it changed; new_trial is true for an account that had no
-- trial before. Ids with no account are not returned.
UPDATE "user" u SET
    trial_ends_at = GREATEST(u.trial_ends_at, now()) + make_interval(days => sqlc.arg(days)::int),
    updated_at = now()
FROM (
    SELECT id, trial_ends_at AS previous_end
    FROM "user"
    WHERE id = ANY(sqlc.arg(user_ids)::uuid[])
) AS previous
WHERE u.id = previous.id
RETURNING u.id, u.trial_ends_at, (previous.previous_end IS NULL)::boolean AS new_trial;
