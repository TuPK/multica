-- One notice per issue, person and milestone. A listener that runs twice, or a status that
-- flips back, inserts nothing new; this index is what makes that hold under a race. Leading
-- issue_id, it also serves the sweep when an issue is deleted.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS job_notice_delivery_milestone_uidx ON job_notice_delivery (issue_id, user_id, milestone);
