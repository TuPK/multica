-- Lessons are written from a settled outcome and from a retrospective, so their source types join
-- the check. NOT VALID adds the rule without scanning the table under a lock; VALIDATE then checks
-- the existing rows without blocking writes.
ALTER TABLE knowledge_link DROP CONSTRAINT IF EXISTS knowledge_link_source_type_check;
ALTER TABLE knowledge_link ADD CONSTRAINT knowledge_link_source_type_check CHECK (source_type IN
    ('issue', 'comment', 'proposal', 'brief', 'project', 'upload', 'url', 'sync', 'outcome', 'retro')) NOT VALID;
ALTER TABLE knowledge_link VALIDATE CONSTRAINT knowledge_link_source_type_check;
