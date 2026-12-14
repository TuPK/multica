ALTER TABLE knowledge_link DROP CONSTRAINT IF EXISTS knowledge_link_source_type_check;
ALTER TABLE knowledge_link ADD CONSTRAINT knowledge_link_source_type_check CHECK (source_type IN
    ('issue', 'comment', 'proposal', 'brief', 'project', 'upload', 'url', 'sync'));
