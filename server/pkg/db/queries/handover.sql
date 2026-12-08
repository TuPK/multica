-- Reads for the handover sheet (profession packs, spec §9). Every query is scoped to the workspace.

-- name: GetHandoverContext :one
-- The issue prefix of the workspace and the title of the request's project, read together.
SELECT w.issue_prefix, COALESCE(p.title, '')::text AS project_title
FROM workspace w
LEFT JOIN project p ON p.id = sqlc.narg('project_id')::uuid AND p.workspace_id = w.id
WHERE w.id = sqlc.arg('workspace_id')::uuid;

-- name: ListHandoverTasks :many
-- The tasks the engine opened under a request, newest first. The caller asks for one more than it
-- keeps to know the list was cut.
SELECT * FROM issue
WHERE parent_issue_id = sqlc.arg('parent_issue_id')::uuid
  AND workspace_id = sqlc.arg('workspace_id')::uuid
  AND flow_task IS NOT NULL
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('row_limit')::int;

-- name: ListHandoverComments :many
-- Comments of the given issues, newest first, for the register codes they cite. Attachments are not read.
SELECT issue_id, content FROM comment
WHERE workspace_id = sqlc.arg('workspace_id')::uuid
  AND issue_id = ANY(sqlc.arg('issue_ids')::uuid[])
  AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('row_limit')::int;

-- name: ListHandoverAgents :many
-- The agents named on a handover, with the provider of their runtime.
SELECT a.id, a.name, COALESCE(a.model, '')::text AS model, COALESCE(r.provider, '')::text AS provider
FROM agent a
LEFT JOIN agent_runtime r ON r.id = a.runtime_id
WHERE a.workspace_id = sqlc.arg('workspace_id')::uuid
  AND a.id = ANY(sqlc.arg('agent_ids')::uuid[]);

-- name: ListHandoverUsers :many
-- The members named on a handover.
SELECT id, name FROM "user"
WHERE id = ANY(sqlc.arg('user_ids')::uuid[]);

-- name: GetLatestSignoffEvent :one
-- The newest sign-off entry of the governance log for a request.
SELECT * FROM governance_event
WHERE workspace_id = sqlc.arg('workspace_id')::uuid
  AND subject_type = 'issue'
  AND subject_id = sqlc.arg('issue_id')::uuid
  AND kind = 'signoff'
ORDER BY created_at DESC, id DESC
LIMIT 1;
