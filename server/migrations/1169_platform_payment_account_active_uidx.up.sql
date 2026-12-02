-- At most one account receives transfers for a currency at a time.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS platform_payment_account_active_uidx ON platform_payment_account (currency) WHERE state = 'active';
