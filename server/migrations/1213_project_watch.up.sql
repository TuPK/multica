-- The project watch (docs/specs/project-watch): one row per watched project, and one
-- row each time an issue loses its last reason to stand still. No foreign keys; the
-- application removes the rows with their issue, project or workspace. kind has no
-- CHECK, so a new kind needs no migration.
SET LOCAL lock_timeout = '2s';

CREATE TABLE IF NOT EXISTS project_watch (
    project_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    state TEXT NOT NULL DEFAULT 'healthy' CHECK (state IN ('healthy', 'waiting_person', 'stalled', 'held', 'finished')),
    evaluated_at TIMESTAMPTZ,
    last_error TEXT,
    error_since TIMESTAMPTZ,
    no_live_since TIMESTAMPTZ,
    act_since TIMESTAMPTZ,
    notified_at TIMESTAMPTZ,
    notify_count INT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS project_watch_finding (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    kind TEXT NOT NULL,
    detail JSONB NOT NULL DEFAULT '{}'::jsonb,
    first_seen_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,
    heal_count INT NOT NULL DEFAULT 0,
    last_heal_at TIMESTAMPTZ,
    lead_wakes INT NOT NULL DEFAULT 0,
    last_wake_at TIMESTAMPTZ,
    last_task_id UUID
);

ALTER TABLE issue_wakeup DROP CONSTRAINT IF EXISTS issue_wakeup_system_rule_check;
ALTER TABLE issue_wakeup ADD CONSTRAINT issue_wakeup_system_rule_check
    CHECK (system_rule IN ('child_done', 'blockers_done', 'project_watch'));
