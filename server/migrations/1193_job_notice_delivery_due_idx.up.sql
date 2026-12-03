-- The retry job's scan: rows waiting to be sent, oldest attempt first.
CREATE INDEX CONCURRENTLY IF NOT EXISTS job_notice_delivery_due_idx ON job_notice_delivery (next_attempt_at) WHERE state IN ('pending', 'deferred');
