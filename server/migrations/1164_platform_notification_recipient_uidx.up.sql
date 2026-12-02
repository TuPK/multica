-- One notice per recipient, kind and queue item. The sweep relies on it to insert
-- each notice once, however many times it runs.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_notification_recipient_uidx ON platform_notification (recipient_user_id, kind, source_id);
