-- Notice refunds have no order, so they go before order_id is NOT NULL again.
DELETE FROM payment_refund WHERE order_id IS NULL;
ALTER TABLE payment_refund DROP CONSTRAINT IF EXISTS payment_refund_target_check;
ALTER TABLE payment_refund DROP CONSTRAINT IF EXISTS payment_refund_kind_check;
ALTER TABLE payment_refund ALTER COLUMN order_id SET NOT NULL;
ALTER TABLE payment_refund
    DROP COLUMN IF EXISTS entitlement_revoked,
    DROP COLUMN IF EXISTS revoke_entitlement,
    DROP COLUMN IF EXISTS notice_id,
    DROP COLUMN IF EXISTS kind;
