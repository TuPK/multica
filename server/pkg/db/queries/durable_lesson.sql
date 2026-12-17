-- Lessons of an agent's repeated failures (durable spec 9.2, as revised). Each row counts one kind of
-- failure for one agent. Every query filters by workspace_id, except the publish pass, which is a
-- system sweep over every workspace.

-- name: UpsertAgentLessonOccurrence :one
-- Counts one more failure of the same kind for the agent. The first failure creates the row with
-- occurrences 1 and published_at NULL; a repeat adds one and refreshes the snapshot the base entry
-- is made from. It returns the row, so the caller knows how many times the kind has happened.
INSERT INTO agent_lesson (
    id, workspace_id, agent_id, agent_name, pattern_key, work_class, verdict, fail_cause, failed_checks,
    title, situation, misses, occurrences, first_outcome_id, last_outcome_id, first_seen_at, last_seen_at
) VALUES (
    sqlc.arg('id'), sqlc.arg('workspace_id'), sqlc.arg('agent_id'), sqlc.arg('agent_name'), sqlc.arg('pattern_key'),
    sqlc.arg('work_class'), sqlc.arg('verdict'), sqlc.arg('fail_cause'), sqlc.arg('failed_checks'),
    sqlc.arg('title'), sqlc.arg('situation'), sqlc.arg('misses'), 1, sqlc.arg('outcome_id'), sqlc.arg('outcome_id'), now(), now()
)
ON CONFLICT (workspace_id, agent_id, pattern_key) DO UPDATE SET
    occurrences = agent_lesson.occurrences + 1,
    last_outcome_id = EXCLUDED.last_outcome_id,
    last_seen_at = EXCLUDED.last_seen_at,
    agent_name = EXCLUDED.agent_name,
    title = EXCLUDED.title,
    situation = EXCLUDED.situation,
    misses = EXCLUDED.misses
RETURNING *;

-- name: ListAgentLessons :many
-- The kinds of failure an agent has, the most repeated first.
SELECT * FROM agent_lesson
WHERE workspace_id = sqlc.arg('workspace_id')
  AND agent_id = sqlc.arg('agent_id')
ORDER BY occurrences DESC, last_seen_at DESC
LIMIT sqlc.arg('row_limit');

-- name: ListAgentLessonsToPublish :many
-- Lessons with no base entry yet, or whose failure recurred since the last entry was written, oldest
-- first, for the publish pass.
SELECT * FROM agent_lesson
WHERE published_at IS NULL OR last_seen_at > published_at
ORDER BY first_seen_at
LIMIT sqlc.arg('row_limit');

-- name: MarkAgentLessonPublished :exec
-- seen_at is the last_seen_at the written entry was made from, so a repeat that lands during the write
-- still looks newer than published_at and is published on the next pass.
UPDATE agent_lesson SET published_at = sqlc.arg('seen_at'), published_writes = published_writes + 1
WHERE workspace_id = sqlc.arg('workspace_id') AND id = sqlc.arg('id');
