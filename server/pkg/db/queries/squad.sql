-- name: CreateSquad :one
INSERT INTO squad (workspace_id, name, description, leader_id, creator_id, avatar_url, template_key)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetSquad :one
SELECT * FROM squad WHERE id = $1;

-- name: GetSquadInWorkspace :one
SELECT * FROM squad WHERE id = $1 AND workspace_id = $2;

-- name: LockSquadForAutopilotAssignment :one
-- Stabilizes the squad-to-leader resolution while an active Autopilot is
-- created, retargeted, or resumed. FOR SHARE conflicts with an ordinary
-- leader_id update, so the caller subsequently locks the same leader Agent
-- whose row Runtime teardown serializes against.
SELECT * FROM squad
WHERE id = $1 AND workspace_id = $2
FOR SHARE;

-- name: LockSquadForUpdate :one
-- Squad leader changes take the exclusive side of the same lock used by
-- Autopilot assignment. The handler then locks the proposed leader Agent and
-- pauses active squad Autopilots when that Agent is unbound.
SELECT * FROM squad
WHERE id = $1 AND workspace_id = $2
FOR UPDATE;

-- name: ListSquads :many
SELECT * FROM squad WHERE workspace_id = $1 AND archived_at IS NULL ORDER BY created_at ASC;

-- name: LockSquadForWorkflowChange :one
-- Serializes concurrent active-workflow switches of one squad.
SELECT * FROM squad
WHERE id = sqlc.arg('id')::uuid
  AND workspace_id = sqlc.arg('workspace_id')::uuid
FOR UPDATE;

-- name: SetSquadActiveWorkflow :one
UPDATE squad SET
    active_workflow_id = sqlc.narg('workflow_id')::uuid,
    updated_at = now()
WHERE id = sqlc.arg('id')::uuid
  AND workspace_id = sqlc.arg('workspace_id')::uuid
RETURNING *;

-- name: ListSquadsUsingIssueWorkflow :many
-- The squads whose active workflow is the given one. A workflow a squad uses
-- cannot be deleted, and an edit to it also remaps those squads' issues.
SELECT * FROM squad
WHERE workspace_id = sqlc.arg('workspace_id')::uuid
  AND active_workflow_id = sqlc.arg('workflow_id')::uuid
ORDER BY created_at, id;

-- name: ListProjectSquadWorkflows :many
-- The squads a project is assigned to, each with the workflow it uses now.
-- A squad with no active workflow has an empty active_workflow_name.
SELECT s.id, s.name, s.active_workflow_id, COALESCE(w.name, '')::text AS active_workflow_name
FROM squad s
LEFT JOIN issue_workflow w ON w.id = s.active_workflow_id AND w.workspace_id = s.workspace_id
WHERE s.workspace_id = sqlc.arg('workspace_id')::uuid
  AND s.id = ANY(sqlc.arg('squad_ids')::uuid[])
ORDER BY s.created_at, s.id;

-- name: ListSquadMemberPreviewRows :many
-- Static squad membership summary for list/hover previews. This deliberately
-- excludes derived runtime/task status; the squad detail members-status
-- endpoint owns live state.
SELECT
    sm.squad_id,
    sm.member_type,
    sm.member_id,
    sm.role
FROM squad_member sm
JOIN squad s ON s.id = sm.squad_id
WHERE s.workspace_id = $1 AND s.archived_at IS NULL
ORDER BY
    sm.squad_id ASC,
    (sm.member_type = 'agent' AND sm.member_id = s.leader_id) DESC,
    sm.created_at ASC;

-- name: ListSquadMemberPreviewRowsBySquad :many
SELECT
    sm.squad_id,
    sm.member_type,
    sm.member_id,
    sm.role
FROM squad_member sm
JOIN squad s ON s.id = sm.squad_id
WHERE sm.squad_id = $1
ORDER BY
    (sm.member_type = 'agent' AND sm.member_id = s.leader_id) DESC,
    sm.created_at ASC;

-- name: ListInvolvedSquadIDs :many
-- Squads whose issues count as the user's agents' work: squads led by an agent
-- the user owns. Must match the squad branch of issueTableInvolvedPredicate.
SELECT s.id
  FROM squad s
  JOIN agent a ON a.id = s.leader_id
 WHERE s.workspace_id = sqlc.arg(workspace_id)
   AND a.workspace_id = sqlc.arg(workspace_id)
   AND a.owner_id     = sqlc.arg(user_id);

-- name: ListAllSquads :many
SELECT * FROM squad WHERE workspace_id = $1 ORDER BY created_at ASC;

-- name: UpdateSquad :one
UPDATE squad SET
    name = COALESCE(sqlc.narg('name'), name),
    description = COALESCE(sqlc.narg('description'), description),
    leader_id = COALESCE(sqlc.narg('leader_id'), leader_id),
    avatar_url = COALESCE(sqlc.narg('avatar_url'), avatar_url),
    instructions = COALESCE(sqlc.narg('instructions'), instructions),
    handoff_mode = COALESCE(sqlc.narg('handoff_mode'), handoff_mode),
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetSquadTemplateKey :one
-- Sets or clears (NULL) the template a squad is made from. COALESCE cannot clear a value, so this is its own query.
UPDATE squad SET template_key = sqlc.narg('template_key'), updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ArchiveSquad :one
-- Archiving frees the squad's company seat. The partial unique index already
-- ignores archived rows; clearing the columns as well keeps archived squads
-- from pointing at a floor that may later be deleted.
UPDATE squad SET archived_at = now(), archived_by = $2, floor_id = NULL, company_slot = NULL, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: GetLiveSquadAtSeat :one
SELECT * FROM squad
WHERE workspace_id = $1 AND floor_id = $2 AND company_slot = $3 AND archived_at IS NULL;

-- name: SetSquadSeat :one
-- Places a live squad on a seat, or unseats it when both columns are NULL. The
-- handler keeps floor_id and company_slot both set or both null.
UPDATE squad SET
    floor_id = sqlc.narg('floor_id'),
    company_slot = sqlc.narg('company_slot'),
    updated_at = now()
WHERE id = sqlc.arg('id') AND workspace_id = sqlc.arg('workspace_id') AND archived_at IS NULL
RETURNING *;

-- name: AddSquadMember :one
INSERT INTO squad_member (squad_id, member_type, member_id, role)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: RemoveSquadMember :execrows
DELETE FROM squad_member
WHERE squad_id = $1 AND member_type = $2 AND member_id = $3;

-- name: DeleteSquadMembersByMember :exec
-- Squad membership carries no FK to member, so member removal must prune it in
-- the same application transaction: a re-invited user must not rejoin squads
-- silently. Scoped to the workspace so the user's squads elsewhere survive.
DELETE FROM squad_member AS sm
USING squad AS s
WHERE sm.squad_id = s.id
  AND s.workspace_id = sqlc.arg(workspace_id)
  AND sm.member_type = 'member'
  AND sm.member_id = sqlc.arg(user_id);

-- name: ListSquadMembers :many
SELECT * FROM squad_member WHERE squad_id = $1 ORDER BY created_at ASC;

-- name: UpdateSquadMemberRole :one
UPDATE squad_member SET role = $4
WHERE squad_id = $1 AND member_type = $2 AND member_id = $3
RETURNING *;

-- name: IsSquadMember :one
SELECT EXISTS(
    SELECT 1 FROM squad_member
    WHERE squad_id = $1 AND member_type = $2 AND member_id = $3
) AS is_member;

-- name: CountSquadMembers :one
SELECT count(*) FROM squad_member WHERE squad_id = $1;

-- name: GetSquadByAssignee :one
-- Look up the squad when an issue is assigned to a squad.
SELECT s.* FROM squad s WHERE s.id = $1 AND s.workspace_id = $2;

-- name: ListSquadsByMember :many
-- Find all squads a given entity belongs to in a workspace.
SELECT s.* FROM squad s
JOIN squad_member sm ON sm.squad_id = s.id
WHERE s.workspace_id = $1 AND sm.member_type = $2 AND sm.member_id = $3
ORDER BY s.created_at ASC;

-- name: TransferSquadAssignees :exec
-- Transfer all issues assigned to a squad to the squad's leader agent.
UPDATE issue SET assignee_type = 'agent', assignee_id = $2, revision = revision + 1, updated_at = now()
WHERE assignee_type = 'squad' AND assignee_id = $1;

-- name: TransferSquadAutopilotsToLeader :exec
-- Mirrors TransferSquadAssignees for autopilot rows: when a squad is archived,
-- any autopilot still pointing at the squad would otherwise dangle and the
-- admission gate would skip every subsequent dispatch with "assignee squad
-- cannot be resolved". Rewrite the assignee in place to the leader agent so
-- the autopilot keeps firing under the same leader-only execution semantics
-- it had a moment before the archive (Path A from MUL-2429).
UPDATE autopilot
SET assignee_type = 'agent',
    assignee_id = $2,
    updated_at = now()
WHERE assignee_type = 'squad' AND assignee_id = $1;

-- name: ListSquadMemberStatusRows :many
-- Per-row join used to build the squad-members status view. One row per
-- (squad_member × in_flight_task); members with no in-flight task return a
-- single row with NULL task_* columns. Human members and agent members
-- with no agent row also return one row with NULL agent_/runtime_ columns.
-- waiting_local_directory stays in the row set so its issue remains visible,
-- but the handler only treats dispatched/running rows as working because the
-- squad status vocabulary has no queued bucket.
SELECT
    sm.id              AS squad_member_id,
    sm.member_type     AS member_type,
    sm.member_id       AS member_id,
    a.archived_at      AS agent_archived_at,
    ar.status          AS runtime_status,
    ar.last_seen_at    AS runtime_last_seen_at,
    atq.id             AS task_id,
    atq.status         AS task_status,
    i.id               AS task_issue_id,
    atq.dispatched_at  AS task_dispatched_at,
    i.number           AS issue_number,
    i.title            AS issue_title,
    i.status           AS issue_status
FROM squad_member sm
LEFT JOIN agent a
       ON sm.member_type = 'agent' AND a.id = sm.member_id
LEFT JOIN agent_runtime ar
       ON ar.id = a.runtime_id
LEFT JOIN agent_task_queue atq
       ON sm.member_type = 'agent'
      AND atq.agent_id = sm.member_id
      AND atq.status IN ('dispatched', 'running', 'waiting_local_directory')
-- A task whose issue the viewer cannot see keeps its row (the member still
-- shows as working) but joins no issue, so the issue link reads as absent.
LEFT JOIN issue i
       ON i.id = atq.issue_id
      -- MUL-8472: private projects the caller cannot see.
      AND (sqlc.narg('hidden_project_ids')::uuid[] IS NULL OR NOT (COALESCE(i.project_id, '00000000-0000-0000-0000-000000000000'::uuid) = ANY(sqlc.narg('hidden_project_ids')::uuid[])))
WHERE sm.squad_id = sqlc.arg('squad_id')
ORDER BY sm.created_at ASC, atq.dispatched_at DESC NULLS LAST;

-- name: IsSquadLeaderInWorkspace :one
-- Whether the agent leads a live squad. A request assigned to a squad leader is
-- worked by the leader, so the project workflow never hands it to anyone else.
SELECT EXISTS (
    SELECT 1 FROM squad
    WHERE workspace_id = $1 AND leader_id = $2 AND archived_at IS NULL
) AS is_leader;

-- name: GetLiveSquadByLeader :one
-- The live squad an agent leads. An agent leads at most one live squad (enforced
-- by squad_live_leader_uidx), so an assignment to that agent is an assignment to
-- this squad.
SELECT * FROM squad
WHERE workspace_id = $1 AND leader_id = $2 AND archived_at IS NULL;

-- name: ListSquadWorkflowSummaries :many
-- What the squad list shows about each squad's workflows: the active workflow,
-- whether it is a flow (enforced), and the size of the squad's library.
SELECT
    s.id AS squad_id,
    w.id AS active_workflow_id,
    w.name AS active_workflow_name,
    (w.flow_config IS NOT NULL)::boolean AS flow_enforced,
    (SELECT COUNT(*) FROM issue_workflow l
     WHERE l.workspace_id = s.workspace_id AND l.squad_id = s.id)::int AS workflow_count
FROM squad s
LEFT JOIN issue_workflow w ON w.id = s.active_workflow_id AND w.workspace_id = s.workspace_id
WHERE s.workspace_id = sqlc.arg('workspace_id')::uuid
  AND s.archived_at IS NULL;

-- name: GetSquadWorkflowSummary :one
SELECT
    s.id AS squad_id,
    w.id AS active_workflow_id,
    w.name AS active_workflow_name,
    (w.flow_config IS NOT NULL)::boolean AS flow_enforced,
    (SELECT COUNT(*) FROM issue_workflow l
     WHERE l.workspace_id = s.workspace_id AND l.squad_id = s.id)::int AS workflow_count
FROM squad s
LEFT JOIN issue_workflow w ON w.id = s.active_workflow_id AND w.workspace_id = s.workspace_id
WHERE s.id = sqlc.arg('id')::uuid
  AND s.workspace_id = sqlc.arg('workspace_id')::uuid;
