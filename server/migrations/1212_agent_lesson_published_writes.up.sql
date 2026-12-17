-- How many times a lesson's base entry has been written. A lesson that recurs after it was published
-- is written again as the next version, and the version it replaces is superseded. A row published
-- before this column existed was written once, under the unsuffixed key.
ALTER TABLE agent_lesson ADD COLUMN IF NOT EXISTS published_writes INTEGER NOT NULL DEFAULT 0;
UPDATE agent_lesson SET published_writes = 1 WHERE published_at IS NOT NULL AND published_writes = 0;
