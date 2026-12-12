-- Runs a project's Stop cancelled, kept so Start can resume them. Holds
-- agent_task_queue ids; no foreign key by project rule, and a stale id is
-- skipped on resume.
ALTER TABLE project ADD COLUMN IF NOT EXISTS resume_task_ids UUID[] NOT NULL DEFAULT '{}';
