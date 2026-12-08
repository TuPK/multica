-- name: RebindPendingHandoffRuns :exec
-- Moves the not-yet-started handoff runs of one agent on an issue to the step the
-- issue just entered. Nothing has run yet, so there is no earlier decision to protect.
UPDATE agent_task_queue SET workflow_step = @workflow_step::text
WHERE issue_id = @issue_id
  AND agent_id = @agent_id
  AND started_at IS NULL
  AND status IN ('queued', 'dispatched', 'deferred')
  AND workflow_step IS NOT NULL
  AND trigger_comment_id IS NULL
  AND delegated_from_task_id IS NULL;
