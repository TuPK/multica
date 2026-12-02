-- Refunds of one order: the sum check and the order page read them.
CREATE INDEX CONCURRENTLY IF NOT EXISTS payment_refund_order_idx ON payment_refund (order_id, recorded_at);
