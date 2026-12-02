-- platform_notification: an item of the platform console's bell for one staff
-- member, such as a signup or a payment notice that waits for a decision. The
-- platform writes it from its own queues and reads it; nothing in Multica reads it.
-- No primary key and no foreign keys: the unique indexes are migrations 1163
-- (id) and 1164 (one notice per recipient, kind and source), and the recipient
-- index is 1165. recipient_user_id names a staff member and source_id names a
-- row of another table; both are validated by the platform.
CREATE TABLE IF NOT EXISTS platform_notification (
    id uuid NOT NULL,
    recipient_user_id uuid NOT NULL,
    kind text NOT NULL,
    source_id text NOT NULL,
    title text NOT NULL,
    destination text NOT NULL,
    read_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
