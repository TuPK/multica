-- The bell's list and unread count read one recipient's rows, newest first.
CREATE INDEX CONCURRENTLY IF NOT EXISTS platform_notification_recipient_idx ON platform_notification (recipient_user_id, created_at DESC);
