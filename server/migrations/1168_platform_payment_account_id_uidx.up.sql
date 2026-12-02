-- The id is part of the authenticated data of the sealed columns and is what orders point
-- at, so two rows must never share it.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_payment_account_id_uidx ON platform_payment_account (id);
