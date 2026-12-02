-- payment_refund: the kind of a refund, and the refunds of a payment notice that has no
-- order. order_refund refunds a paid order (the only kind that can change the order or
-- revoke an entitlement); notice_refund refunds money a notice reported that no paid order
-- owns (late_payment, duplicate_payment, unknown_code) and changes nothing else.
-- notice_id is the payment_notice id; no foreign key, the platform validates it.
-- revoke_entitlement is what staff asked for at completion; entitlement_revoked is what
-- the platform did. Existing rows are order refunds.
ALTER TABLE payment_refund
    ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'order_refund',
    ADD COLUMN IF NOT EXISTS notice_id uuid,
    ADD COLUMN IF NOT EXISTS revoke_entitlement boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS entitlement_revoked boolean NOT NULL DEFAULT false;

ALTER TABLE payment_refund ALTER COLUMN order_id DROP NOT NULL;

ALTER TABLE payment_refund DROP CONSTRAINT IF EXISTS payment_refund_kind_check;
ALTER TABLE payment_refund ADD CONSTRAINT payment_refund_kind_check
    CHECK (kind IN ('order_refund', 'notice_refund'));

ALTER TABLE payment_refund DROP CONSTRAINT IF EXISTS payment_refund_target_check;
ALTER TABLE payment_refund ADD CONSTRAINT payment_refund_target_check
    CHECK ((kind = 'order_refund' AND order_id IS NOT NULL)
        OR (kind = 'notice_refund' AND notice_id IS NOT NULL));
