-- Job notices (phase 3, spec 5.3). The status listener queues a row when a job
-- needs its requester or is done, the retry job claims and settles the rows, and
-- the requester's preference decides whether anything is sent.

-- name: GetJobNoticePreference :one
SELECT * FROM job_notice_preference
WHERE workspace_id = @workspace_id AND user_id = @user_id;

-- name: LockJobNoticeRefs :exec
-- Serializes the queueing of one person's notices in one workspace, so two of them
-- never compute the same short number. Held until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended(@lock_key::text, 0));

-- name: CreateJobNoticeDelivery :execrows
-- @now is the application clock, the same one the retry job claims against.
-- ref_number is the person's next short number in the workspace; the caller holds
-- LockJobNoticeRefs, and the unique index on (workspace_id, user_id, ref_number)
-- is the backstop. A row that exists for (issue, person, milestone) is left alone,
-- whatever its state, so a status that flips back and forth is announced once.
INSERT INTO job_notice_delivery (
    id, workspace_id, issue_id, user_id, installation_id, milestone, ref_number,
    state, attempts, next_attempt_at, expires_at, created_at
) VALUES (
    @id, @workspace_id, @issue_id, @user_id, @installation_id, @milestone,
    (SELECT COALESCE(MAX(d.ref_number), 0) + 1 FROM job_notice_delivery d
      WHERE d.workspace_id = @workspace_id AND d.user_id = @user_id),
    'pending', 0, @now, @expires_at, @now
)
ON CONFLICT (issue_id, user_id, milestone) DO NOTHING;

-- name: ClaimDueJobNoticeDeliveries :many
-- Takes up to @row_limit due rows and moves their next attempt to @lease_until,
-- so an overlapping run skips them while this one sends. A run that dies leaves
-- the lease to expire, and the rows come back.
UPDATE job_notice_delivery SET next_attempt_at = @lease_until
WHERE id IN (
    SELECT d.id FROM job_notice_delivery d
    WHERE d.state IN ('pending', 'deferred')
      AND d.next_attempt_at <= @due_at
    ORDER BY d.next_attempt_at, d.id
    LIMIT @row_limit
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: RecordJobNoticeDeliveryOutcome :execrows
-- One write for every outcome: sent, failed, deferred or pending with a backoff.
UPDATE job_notice_delivery
SET state = @state,
    attempts = @attempts,
    next_attempt_at = @next_attempt_at,
    last_error = @last_error,
    delivered_at = sqlc.narg('delivered_at')
WHERE id = @id;

-- name: GetJobNoticeBinding :one
-- The person's chat link on the installation a notice was queued for, while the
-- installation is still active. No row means the person unlinked the chat or the
-- bot was removed, and nothing is sent.
SELECT b.* FROM channel_user_binding b
JOIN channel_installation ci ON ci.id = b.installation_id
WHERE b.workspace_id = @workspace_id
  AND b.multica_user_id = @user_id
  AND b.installation_id = @installation_id
  AND ci.status = 'active'
ORDER BY b.bound_at DESC
LIMIT 1;

-- name: GetJobNoticeSummarySource :one
-- The newest comment an agent left on the issue, which is what a person is asked
-- to look at when a job needs them. Only its first lines are ever sent.
SELECT content FROM comment
WHERE issue_id = @issue_id
  AND workspace_id = @workspace_id
  AND author_type = 'agent'
  AND type = 'comment'
  AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: DeleteWorkspaceJobNotices :exec
-- The queue and the preferences of a workspace being deleted. One statement, so
-- the teardown hook is one line.
WITH cleared_preferences AS (
    DELETE FROM job_notice_preference p WHERE p.workspace_id = $1
)
DELETE FROM job_notice_delivery d WHERE d.workspace_id = $1;

-- name: DeleteUserJobNotices :exec
-- The queue and the preferences of an account being deleted.
WITH cleared_preferences AS (
    DELETE FROM job_notice_preference p WHERE p.user_id = $1
)
DELETE FROM job_notice_delivery d WHERE d.user_id = $1;

-- name: GetJobNoticeByRef :one
-- The notice a person's short number names. The number is counted per workspace
-- and person, so the three together are the only key: another person's number,
-- or the same number in another workspace, is no row.
SELECT * FROM job_notice_delivery
WHERE workspace_id = @workspace_id
  AND user_id = @user_id
  AND ref_number = @ref_number;

-- name: ListWaitingJobNoticeRefs :many
-- The numbers a person can still answer without naming one: notices that were
-- sent, have not expired, and whose job still waits for them. Closed jobs and
-- expired numbers are left out.
SELECT d.ref_number, d.issue_id
FROM job_notice_delivery d
JOIN issue i ON i.id = d.issue_id AND i.workspace_id = d.workspace_id
WHERE d.workspace_id = @workspace_id
  AND d.user_id = @user_id
  AND d.milestone = 'needs_you'
  AND d.state = 'sent'
  AND d.expires_at > @now
  AND i.status IN ('in_review', 'blocked')
ORDER BY d.ref_number;

-- name: HasOpenProposalForIssue :one
-- A job that is a company decision (a proposal still waiting, or sent back for
-- changes) is decided on the web, never from chat.
SELECT EXISTS (
    SELECT 1 FROM proposal
    WHERE workspace_id = @workspace_id
      AND issue_id = @issue_id
      AND state IN ('pending', 'revising')
);

-- name: UpsertJobNoticePreference :one
-- Writes one person's choice in one workspace; the unique index on
-- (workspace_id, user_id) makes it one row.
INSERT INTO job_notice_preference (workspace_id, user_id, enabled, include_summary)
VALUES (@workspace_id, @user_id, @enabled, @include_summary)
ON CONFLICT (workspace_id, user_id) DO UPDATE
SET enabled = EXCLUDED.enabled,
    include_summary = EXCLUDED.include_summary,
    updated_at = now()
RETURNING *;

-- name: HasActiveZaloBinding :one
-- Whether the person has linked a chat on an active Zalo installation of the workspace.
SELECT EXISTS (
    SELECT 1 FROM channel_user_binding b
    JOIN channel_installation ci ON ci.id = b.installation_id
    WHERE b.workspace_id = @workspace_id
      AND b.multica_user_id = @user_id
      AND b.channel_type = 'zalo'
      AND ci.status = 'active'
) AS linked;

-- name: ListLatestJobNoticeDeliveryByInstallation :many
-- For each installation of the workspace, its newest notice that was tried: the state
-- and last_error the channel page shows. Rows still waiting for a first attempt do
-- not count.
SELECT DISTINCT ON (d.installation_id) d.installation_id, d.state, d.last_error
FROM job_notice_delivery d
WHERE d.workspace_id = @workspace_id
  AND (d.attempts > 0 OR d.state IN ('sent', 'failed'))
ORDER BY d.installation_id, d.created_at DESC, d.id DESC;
