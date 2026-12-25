-- When a notice last named the finding. A stall nobody was told about is told at once,
-- whatever the pace of the project's reminders.
SET LOCAL lock_timeout = '2s';

ALTER TABLE project_watch_finding ADD COLUMN IF NOT EXISTS told_at TIMESTAMPTZ;
