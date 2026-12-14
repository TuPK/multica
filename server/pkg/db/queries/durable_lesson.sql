-- Lessons of an agent's repeated failures (durable spec 9.2, as revised). Every query filters by
-- workspace_id.

-- name: UpsertAgentLessonOccurrence :one
-- Counts one more failure of the same kind for the agent. The first failure creates the row with
-- occurrences 1; a repeat adds one and moves last_seen_at. It returns the row, so the caller knows
-- how many times the kind has happened.
INSERT INTO agent_lesson (
    id, workspace_id, agent_id, pattern_key, work_class, verdict, fail_cause, failed_checks,
    title, occurrences, first_outcome_id, last_outcome_id, first_seen_at, last_seen_at
) VALUES (
    sqlc.arg('id'), sqlc.arg('workspace_id'), sqlc.arg('agent_id'), sqlc.arg('pattern_key'),
    sqlc.arg('work_class'), sqlc.arg('verdict'), sqlc.arg('fail_cause'), sqlc.arg('failed_checks'),
    sqlc.arg('title'), 1, sqlc.arg('outcome_id'), sqlc.arg('outcome_id'), now(), now()
)
ON CONFLICT (workspace_id, agent_id, pattern_key) DO UPDATE SET
    occurrences = agent_lesson.occurrences + 1,
    last_outcome_id = EXCLUDED.last_outcome_id,
    last_seen_at = EXCLUDED.last_seen_at,
    title = EXCLUDED.title
RETURNING *;

-- name: ListAgentLessons :many
-- The kinds of failure an agent has, the most repeated first.
SELECT * FROM agent_lesson
WHERE workspace_id = sqlc.arg('workspace_id')
  AND agent_id = sqlc.arg('agent_id')
ORDER BY occurrences DESC, last_seen_at DESC
LIMIT sqlc.arg('row_limit');
