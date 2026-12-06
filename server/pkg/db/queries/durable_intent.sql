-- Rehearsed actions (durable spec 5.2, F4). A state move is a single guarded UPDATE:
-- the WHERE names the state it leaves, so a second decision on the same intent
-- changes no row (the caller answers 409).

-- name: InsertEffectIntent :one
INSERT INTO effect_intent (workspace_id, task_id, agent_id, issue_id, source, target,
    effect_class, reversibility, call, call_sha256, preview, rationale, predicted, expires_at, batch_key)
VALUES (
    sqlc.arg('workspace_id')::uuid,
    sqlc.narg('task_id')::uuid,
    sqlc.narg('agent_id')::uuid,
    sqlc.narg('issue_id')::uuid,
    sqlc.arg('source')::text,
    sqlc.arg('target')::text,
    sqlc.arg('effect_class')::text,
    sqlc.arg('reversibility')::text,
    sqlc.arg('call')::jsonb,
    sqlc.arg('call_sha256')::text,
    sqlc.arg('preview')::jsonb,
    sqlc.arg('rationale')::text,
    sqlc.narg('predicted')::jsonb,
    sqlc.arg('expires_at')::timestamptz,
    sqlc.arg('batch_key')::text
)
RETURNING *;

-- name: GetEffectIntent :one
SELECT * FROM effect_intent
WHERE id = sqlc.arg('id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid;

-- name: GetEffectIntentForUpdate :one
-- Locks the intent for the approval transaction (durable spec 5.3).
SELECT * FROM effect_intent
WHERE id = sqlc.arg('id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid
FOR UPDATE;

-- name: ListEffectIntents :many
SELECT * FROM effect_intent
WHERE workspace_id = sqlc.arg('workspace_id')::uuid
    AND (sqlc.narg('state')::text IS NULL OR state = sqlc.narg('state')::text)
    AND (sqlc.arg('allow_unresolved')::boolean OR issue_id IS NULL OR EXISTS (
        SELECT 1 FROM issue i
        WHERE i.id = effect_intent.issue_id AND i.workspace_id = effect_intent.workspace_id
    ))
    AND (sqlc.narg('hidden_project_ids')::uuid[] IS NULL OR NOT EXISTS (
        SELECT 1 FROM issue i
        WHERE i.id = effect_intent.issue_id AND i.workspace_id = effect_intent.workspace_id
          AND i.project_id = ANY(sqlc.narg('hidden_project_ids')::uuid[])
    ))
ORDER BY created_at DESC
LIMIT sqlc.arg('row_limit')::integer;

-- name: ApproveEffectIntent :execrows
-- pending to approved, with the call the platform will run (edited or not) and its hash.
UPDATE effect_intent SET
    state = 'approved',
    call = sqlc.arg('call')::jsonb,
    call_sha256 = sqlc.arg('call_sha256')::text,
    decided_by = sqlc.arg('decided_by')::uuid,
    decided_at = now(),
    decision_note = sqlc.arg('decision_note')::text
WHERE id = sqlc.arg('id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid AND state = 'pending';

-- name: SetEffectIntentOutcome :execrows
-- approved to executed or failed, once the platform has run the call.
UPDATE effect_intent SET state = sqlc.arg('state')::text
WHERE id = sqlc.arg('id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid AND state = 'approved';

-- name: RejectEffectIntent :execrows
UPDATE effect_intent SET
    state = 'rejected',
    decided_by = sqlc.arg('decided_by')::uuid,
    decided_at = now(),
    decision_note = sqlc.arg('decision_note')::text
WHERE id = sqlc.arg('id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid AND state = 'pending';

-- name: ExpirePendingEffectIntents :many
-- Moves a bounded batch of pending intents past their expiry to expired, skipping rows
-- locked by concurrent decisions. The RETURNING rows are the ones this batch expired,
-- so each agent is woken once.
UPDATE effect_intent SET state = 'expired', decided_at = now()
WHERE id IN (
    SELECT id FROM effect_intent
    WHERE state = 'pending' AND expires_at <= sqlc.arg('now')::timestamptz
    ORDER BY expires_at ASC, id ASC
    LIMIT sqlc.arg('row_limit')::integer
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: LinkEffectEventToIntent :exec
UPDATE effect_event SET intent_id = sqlc.arg('intent_id')::uuid
WHERE id = sqlc.arg('id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid
  AND status = 'awaiting' AND intent_id IS NULL;

-- name: FinishEffectEventForIntent :execrows
-- The rehearsed action's event follows its intent: awaiting to executed, blocked, or failed.
-- When executed, undo, undo_until and result are recorded in the same transition.
UPDATE effect_event SET
    status = sqlc.arg('status')::text,
    undo = COALESCE(sqlc.narg('undo')::jsonb, undo),
    undo_until = COALESCE(sqlc.narg('undo_until')::timestamptz, undo_until),
    result = COALESCE(sqlc.narg('result')::jsonb, result)
WHERE intent_id = sqlc.arg('intent_id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid
  AND status = 'awaiting'
  AND sqlc.arg('status')::text IN ('executed', 'blocked', 'failed');

-- name: CancelEffectEventForIntent :execrows
-- A rejected or expired intent's event goes to blocked: the action did not run.
UPDATE effect_event SET status = 'blocked'
WHERE intent_id = sqlc.arg('intent_id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid AND status = 'awaiting';

-- name: GetEffectEventByIntent :one
-- The event a rehearsal wrote, which names the member the call runs for.
SELECT * FROM effect_event
WHERE intent_id = sqlc.arg('intent_id')::uuid AND workspace_id = sqlc.arg('workspace_id')::uuid
ORDER BY created_at ASC
LIMIT 1;

-- name: GetLatestEffectIntentForTarget :one
-- The newest intent of one target on an issue: a flow task holds one intent per round (durable spec 5.4).
SELECT * FROM effect_intent
WHERE workspace_id = sqlc.arg('workspace_id')::uuid AND issue_id = sqlc.arg('issue_id')::uuid AND target = sqlc.arg('target')
ORDER BY created_at DESC
LIMIT 1;

-- name: ListPendingEffectIntentsForIssue :many
-- The actions waiting for a decision on one issue, oldest first. A comment approval decides among these.
SELECT * FROM effect_intent
WHERE workspace_id = sqlc.arg('workspace_id')::uuid AND issue_id = sqlc.arg('issue_id')::uuid AND state = 'pending'
ORDER BY created_at ASC;

-- name: GetOpenDeclaredIntent :one
-- The declared action an agent made on an issue that is still open: approved and not yet used,
-- waiting for a decision, or declined. A repeated declaration of the same action (same target,
-- class and call) finds it. An approval comes first, then a waiting copy, then a decline: a newer
-- pending copy from before the reuse fix must not hide an approval, and a decline is not re-asked.
SELECT * FROM effect_intent
WHERE workspace_id = sqlc.arg('workspace_id')::uuid
    AND source = 'declared'
    AND agent_id = sqlc.arg('agent_id')::uuid
    AND issue_id = sqlc.arg('issue_id')::uuid
    AND target = sqlc.arg('target')::text
    AND effect_class = sqlc.arg('effect_class')::text
    AND call_sha256 = sqlc.arg('call_sha256')::text
    AND state IN ('approved', 'pending', 'rejected')
ORDER BY CASE state WHEN 'approved' THEN 0 WHEN 'pending' THEN 1 ELSE 2 END, created_at DESC
LIMIT 1;

-- name: ListHeldEffectIntentsForIssue :many
-- The decisions on one issue that hold it: waiting for a person, or declined by one. A run that
-- ended while one is open is not re-run on its own.
SELECT * FROM effect_intent
WHERE workspace_id = sqlc.arg('workspace_id')::uuid AND issue_id = sqlc.arg('issue_id')::uuid
    AND state IN ('pending', 'rejected')
ORDER BY created_at ASC;

-- name: GetOpenPluginActionIntent :one
-- The held Action API write an identical request made: approved and not yet used, waiting for a
-- decision, or declined. A retry of the same request finds it, so one approval covers one write.
SELECT * FROM effect_intent
WHERE workspace_id = sqlc.arg('workspace_id')::uuid
    AND source = 'plugin_action'
    AND target = sqlc.arg('target')::text
    AND effect_class = sqlc.arg('effect_class')::text
    AND call_sha256 = sqlc.arg('call_sha256')::text
    AND state IN ('approved', 'pending', 'rejected')
ORDER BY CASE state WHEN 'approved' THEN 0 WHEN 'pending' THEN 1 ELSE 2 END, created_at DESC
LIMIT 1;
