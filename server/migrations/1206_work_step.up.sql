-- One row per completed agent task: the unit that step verdicts, lessons and the evolution view
-- are attributed to. A background pass writes it from completed tasks, so no agent run is needed.
-- kind separates work from verification runs so verification cost can be measured on its own.
-- No foreign keys: the issue, task, agent and squad are checked in the application. Uniqueness on
-- task_id is a concurrent index in the next migration.
CREATE TABLE IF NOT EXISTS work_step (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    task_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    squad_id UUID,
    project_id UUID,
    stage TEXT NOT NULL DEFAULT '' CHECK (char_length(stage) <= 100),
    kind TEXT NOT NULL DEFAULT 'work' CHECK (kind IN ('work', 'verification')),
    verdict TEXT NOT NULL DEFAULT 'none'
        CHECK (verdict IN ('none', 'pass', 'partial', 'fail', 'unverified')),
    reason_codes TEXT[] NOT NULL DEFAULT '{}',
    tokens_in BIGINT NOT NULL DEFAULT 0,
    tokens_out BIGINT NOT NULL DEFAULT 0,
    completed_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
