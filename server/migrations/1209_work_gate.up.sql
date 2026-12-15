-- The result a reviewer or QA run gives its gate on an issue: pass, partial or fail, with reason
-- codes when it is not a pass. One row per run (task). The step verdicts of the issue are derived
-- from these rows and from the issue's transitions. No foreign keys; relations are checked in the
-- application. The unique index on task_id is in the next migration.
CREATE TABLE IF NOT EXISTS work_gate (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    task_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    result TEXT NOT NULL CHECK (result IN ('pass', 'partial', 'fail')),
    reason_codes TEXT[] NOT NULL DEFAULT '{}',
    note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 4000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
