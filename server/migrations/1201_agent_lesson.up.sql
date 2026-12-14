-- One row per agent and kind of failure. A failure that repeats adds to occurrences rather than
-- a new row. pattern_key is a hash of the kind, so the row is found by one unique index. No
-- foreign keys: the agent and the outcomes are checked in the application.
CREATE TABLE IF NOT EXISTS agent_lesson (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    pattern_key TEXT NOT NULL CHECK (char_length(pattern_key) <= 128),
    work_class TEXT NOT NULL DEFAULT '' CHECK (char_length(work_class) <= 200),
    verdict TEXT NOT NULL CHECK (verdict IN ('partial', 'fail')),
    fail_cause TEXT NOT NULL DEFAULT '',
    failed_checks TEXT[] NOT NULL DEFAULT '{}',
    title TEXT NOT NULL DEFAULT '' CHECK (char_length(title) <= 500),
    occurrences INTEGER NOT NULL DEFAULT 1 CHECK (occurrences >= 1),
    first_outcome_id UUID NOT NULL,
    last_outcome_id UUID NOT NULL,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
