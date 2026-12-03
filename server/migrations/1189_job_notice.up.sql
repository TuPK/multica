-- job_notice_delivery: one notice that a job needs its requester or is done (phase 3,
-- spec 5.3). The status listener writes a pending row; the retry job sends it, defers it
-- through quiet hours, or reschedules it with backoff.
--
-- milestone: needs_you or done. One row per (issue, user, milestone), so a status that
-- flips back and forth is announced once. ref_number is the short number the recipient
-- sees (#3), counted per workspace and user. expires_at is when the number stops
-- answering. installation_id is the chat installation the notice goes through.
-- state: pending (waiting for its next attempt), deferred (inside quiet hours;
-- next_attempt_at is the window's end), sent, failed (permanent, or out of attempts).
-- attempts counts sends tried. last_error is the last failure, with no credentials in it.
--
-- job_notice_preference: a person's choice per workspace. A person with no row gets
-- notices with a summary.
--
-- No primary keys and no foreign keys: the issue, the workspace and the person are
-- validated in application code, and delivery failure never changes the job. The unique
-- indexes and the retry scan index are the migrations after this one.
CREATE TABLE IF NOT EXISTS job_notice_delivery (
    id              UUID NOT NULL DEFAULT gen_random_uuid(),
    workspace_id    UUID NOT NULL,
    issue_id        UUID NOT NULL,
    user_id         UUID NOT NULL,
    installation_id UUID NOT NULL,
    milestone       TEXT NOT NULL CHECK (milestone IN ('needs_you', 'done')),
    ref_number      INTEGER NOT NULL CHECK (ref_number > 0),
    state           TEXT NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending', 'sent', 'failed', 'deferred')),
    attempts        INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error      TEXT NOT NULL DEFAULT '' CHECK (char_length(last_error) <= 1000),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL,
    delivered_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS job_notice_preference (
    workspace_id    UUID NOT NULL,
    user_id         UUID NOT NULL,
    enabled         BOOLEAN NOT NULL DEFAULT true,
    include_summary BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
