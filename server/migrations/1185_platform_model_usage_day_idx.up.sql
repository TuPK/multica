-- The global daily cap sums every workspace's usage for one day.
CREATE INDEX CONCURRENTLY IF NOT EXISTS platform_model_usage_day_idx ON platform_model_usage (usage_day);
