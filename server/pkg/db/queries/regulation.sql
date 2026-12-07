-- name: GetWorkspaceRegulation :one
SELECT * FROM workspace_regulation
WHERE workspace_id = $1 AND regulation_id = $2;

-- name: InsertWorkspaceRegulation :exec
INSERT INTO workspace_regulation (workspace_id, regulation_id, version, seen_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (workspace_id, regulation_id) DO NOTHING;

-- name: SetWorkspaceRegulationVersion :exec
UPDATE workspace_regulation
SET version = $3, seen_at = $4
WHERE workspace_id = $1 AND regulation_id = $2;

-- name: ListWorkspaceRegulationsByRegulation :many
SELECT * FROM workspace_regulation
WHERE regulation_id = $1
ORDER BY workspace_id;

-- name: ListWorkspaceIDsWithSquadTemplates :many
SELECT DISTINCT workspace_id FROM squad
WHERE archived_at IS NULL AND template_key IS NOT NULL
ORDER BY workspace_id;

-- name: ListWorkspaceSquadTemplateKeys :many
SELECT DISTINCT template_key FROM squad
WHERE workspace_id = $1 AND archived_at IS NULL AND template_key IS NOT NULL
ORDER BY template_key;

-- name: ListCommentsCitingCode :many
-- Comments of the workspace whose text matches the pattern (a whole-code regex, built by the caller),
-- newest first. Attachments are not read.
SELECT id, issue_id, content, created_at FROM comment
WHERE workspace_id = sqlc.arg(workspace_id)
  AND content ~ sqlc.arg(pattern)
  AND created_at >= sqlc.arg(since)
  AND deleted_at IS NULL
ORDER BY created_at DESC
LIMIT sqlc.arg(max_rows);

-- name: GetIssueTitleInWorkspace :one
SELECT id FROM issue
WHERE workspace_id = $1 AND title = $2
LIMIT 1;
