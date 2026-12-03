-- The retry job settles a row by its id.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS job_notice_delivery_id_uidx ON job_notice_delivery (id);
