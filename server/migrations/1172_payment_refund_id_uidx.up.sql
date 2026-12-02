-- The id is what the console and the audit trail name a refund by, so two rows must never share it.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS payment_refund_id_uidx ON payment_refund (id);
