-- The attention ledger (durable spec 7.3, F6). Every query filters by workspace_id; there
-- are no foreign keys. The budget is read and written through the service, which decides
-- each state.

-- name: InsertAttentionLedger :one
-- A question's row. A question already in the ledger keeps its row and state, so admitting
-- it again changes nothing and returns the state it has.
INSERT INTO attention_ledger (id, workspace_id, squad_id, subject_type, subject_id, reason, estimated_minutes, state, week_start, prediction_about_member_id)
VALUES (
    sqlc.arg(id), sqlc.arg(workspace_id), sqlc.narg(squad_id), sqlc.arg(subject_type), sqlc.arg(subject_id),
    sqlc.arg(reason), sqlc.arg(estimated_minutes)::float8, sqlc.arg(state), sqlc.arg(week_start), sqlc.narg(prediction_about_member_id)
)
ON CONFLICT (subject_type, subject_id) DO UPDATE SET subject_type = EXCLUDED.subject_type
RETURNING state;

-- name: GetWorkspaceAttentionSettings :one
SELECT attention_minutes_per_week, attention_split FROM workspace
WHERE id = sqlc.arg(workspace_id);

-- name: SumSquadAttentionMinutes :one
-- The minutes a squad has spent in one week: delivered and answered questions. Queued and
-- delegated ones spend nothing.
SELECT COALESCE(SUM(estimated_minutes), 0)::float8 AS minutes FROM attention_ledger
WHERE workspace_id = sqlc.arg(workspace_id) AND squad_id = sqlc.arg(squad_id)
  AND week_start = sqlc.arg(week_start) AND state IN ('delivered', 'answered');

-- name: ListLiveSquadAttentionWeights :many
-- Each live squad with its active goals, the weights of the goals split.
SELECT s.id AS squad_id,
       (SELECT COUNT(*) FROM goal g
         WHERE g.workspace_id = s.workspace_id AND g.owner_type = 'squad'
           AND g.owner_id = s.id AND g.status = 'active')::bigint AS active_goals
FROM squad s
WHERE s.workspace_id = sqlc.arg(workspace_id) AND s.archived_at IS NULL
ORDER BY s.id;

-- name: MarkAttentionAnswered :execrows
-- The person decided the question. A question with no row, or one already answered, is
-- left as it is. A question the Secretary predicted at 0.8 or more costs half its estimate
-- (spec 7.2); the estimate is halved here, once, because the state guard stops a second answer.
UPDATE attention_ledger
SET state = 'answered', answered_at = now(), actual_seconds = sqlc.narg(actual_seconds)::integer,
    estimated_minutes = CASE WHEN sqlc.arg(predicted_discount)::boolean THEN estimated_minutes * 0.5 ELSE estimated_minutes END
WHERE subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id)
  AND state IN ('queued', 'delivered');

-- name: MarkAttentionDelegated :execrows
-- A question the person's delegation decided spends no minutes (spec 6.5). Only an open question
-- takes it, so a question already answered or delegated is left as it is.
UPDATE attention_ledger
SET state = 'delegated', estimated_minutes = 0
WHERE workspace_id = sqlc.arg(workspace_id) AND subject_type = sqlc.arg(subject_type)
  AND subject_id = sqlc.arg(subject_id) AND state IN ('queued', 'delivered');

-- name: MaxPredictionConfidenceForSubject :one
-- The highest confidence predicted for a question in the workspace, 0 when none was predicted.
SELECT COALESCE(MAX(confidence), 0)::float8 AS max_confidence
FROM decision_prediction
WHERE workspace_id = sqlc.arg(workspace_id) AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id);

-- name: ListQueuedAttentionAsks :many
-- The questions waiting for the budget, in the order the brief shows them: the reasons that
-- block a decision first, then the oldest.
SELECT subject_type, subject_id, squad_id, reason, estimated_minutes::float8 AS estimated_minutes, created_at
FROM attention_ledger
WHERE workspace_id = sqlc.arg(workspace_id) AND state = 'queued'
ORDER BY CASE reason
           WHEN 'irreversible' THEN 0
           WHEN 'judgment' THEN 1
           WHEN 'policy' THEN 2
           WHEN 'verification' THEN 3
           WHEN 'missing_access' THEN 4
           ELSE 5
         END,
         created_at, subject_id
LIMIT sqlc.arg(row_limit);

-- name: GetAgentHomeSquadID :one
-- The squad an agent works for, which is the squad an agent's question is charged to.
SELECT home_squad_id FROM agent
WHERE id = sqlc.arg(id) AND workspace_id = sqlc.arg(workspace_id);

-- name: SumAttentionMinutesSince :one
-- The minutes people spent deciding in [since, until) across the workspace, and how many
-- questions were admitted in it. Delivered and answered questions spend minutes; a window with
-- no question has no reading.
SELECT COUNT(*)::int AS asks,
       COALESCE(SUM(CASE WHEN state IN ('delivered', 'answered') THEN estimated_minutes ELSE 0 END), 0)::float8 AS minutes
FROM attention_ledger
WHERE workspace_id = sqlc.arg(workspace_id)
  AND created_at >= sqlc.arg(since) AND created_at < sqlc.arg(until);

-- name: SetWorkspaceAttentionBudget :one
-- The workspace's weekly attention budget and how it is split between squads (spec 7.3).
UPDATE workspace
SET attention_minutes_per_week = sqlc.arg(minutes_per_week), attention_split = sqlc.arg(split)
WHERE id = sqlc.arg(workspace_id)
RETURNING attention_minutes_per_week, attention_split;

-- name: ListQueuedAttentionForMember :many
-- The questions queued for one person, oldest first: the ones addressed to the member and, when
-- include_unassigned is set (owners and admins), the ones addressed to no one (durable spec 7.5).
SELECT subject_type, subject_id, reason, estimated_minutes::float8 AS estimated_minutes, created_at
FROM attention_ledger
WHERE workspace_id = sqlc.arg(workspace_id) AND state = 'queued'
  AND (member_id = sqlc.arg(member_id) OR (sqlc.arg(include_unassigned)::boolean AND member_id IS NULL))
ORDER BY created_at, subject_id
LIMIT sqlc.arg(row_limit);

-- name: ListAttentionPredictionRetries :many
SELECT a.subject_type, a.subject_id, a.prediction_about_member_id
FROM attention_ledger a
WHERE a.workspace_id = sqlc.arg(workspace_id)
  AND a.state IN ('queued', 'delivered')
  AND a.subject_type IN ('proposal', 'effect_intent', 'outcome_check', 'inquiry')
  AND (
    (a.subject_type = 'proposal' AND EXISTS (
      SELECT 1 FROM proposal p JOIN issue i ON i.id = p.issue_id AND i.workspace_id = p.workspace_id
      WHERE p.id = a.subject_id AND p.workspace_id = a.workspace_id))
    OR (a.subject_type = 'effect_intent' AND EXISTS (
      SELECT 1 FROM effect_intent e WHERE e.id = a.subject_id AND e.workspace_id = a.workspace_id))
    OR (a.subject_type = 'outcome_check' AND EXISTS (
      SELECT 1 FROM work_outcome o WHERE o.id = a.subject_id AND o.workspace_id = a.workspace_id))
    OR (a.subject_type = 'inquiry' AND EXISTS (
      SELECT 1 FROM brief_inquiry b WHERE b.id = a.subject_id AND b.workspace_id = a.workspace_id))
  )
  AND EXISTS (
    SELECT 1 FROM principal_profile p
    JOIN member m ON m.workspace_id = p.workspace_id AND m.user_id = p.member_id
    WHERE p.workspace_id = a.workspace_id AND p.status = 'active' AND m.role IN ('owner', 'admin')
      AND p.member_id IS DISTINCT FROM a.prediction_about_member_id
      AND NOT EXISTS (
        SELECT 1 FROM decision_prediction d
        WHERE d.workspace_id = a.workspace_id AND d.subject_type = a.subject_type
          AND d.subject_id = a.subject_id AND d.member_id = p.member_id
          AND (d.resolved_at IS NOT NULL OR d.predicted <> '' OR (d.predictor_task_id IS NOT NULL AND NOT EXISTS (
            SELECT 1 FROM agent_task_queue t JOIN agent ag ON ag.id = t.agent_id
            WHERE t.id = d.predictor_task_id AND ag.workspace_id = d.workspace_id
              AND t.status IN ('failed', 'cancelled', 'completed')
          )))
      )
  )
ORDER BY a.created_at, a.subject_id
LIMIT sqlc.arg(row_limit);

-- name: GetAttentionPredictionSubject :one
SELECT prediction_about_member_id FROM attention_ledger
WHERE workspace_id = sqlc.arg(workspace_id) AND subject_type = sqlc.arg(subject_type)
  AND subject_id = sqlc.arg(subject_id);
