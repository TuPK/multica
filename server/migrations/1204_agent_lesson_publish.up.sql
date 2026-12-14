-- A lesson is written when its outcome settles, in the same transaction, and published to the lessons
-- base later by a background pass. These columns hold what that pass needs: the situation, the criteria
-- that were not met with the verifier's notes, the agent's name, and when the base entry was made.
-- published_at is NULL until the base entry exists.
ALTER TABLE agent_lesson ADD COLUMN IF NOT EXISTS agent_name TEXT NOT NULL DEFAULT '' CHECK (char_length(agent_name) <= 200);
ALTER TABLE agent_lesson ADD COLUMN IF NOT EXISTS situation TEXT NOT NULL DEFAULT '' CHECK (char_length(situation) <= 2000);
ALTER TABLE agent_lesson ADD COLUMN IF NOT EXISTS misses TEXT NOT NULL DEFAULT '' CHECK (char_length(misses) <= 8000);
ALTER TABLE agent_lesson ADD COLUMN IF NOT EXISTS published_at TIMESTAMPTZ;
