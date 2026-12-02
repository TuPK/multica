-- name: InsertPaymentRefund :one
INSERT INTO payment_refund (kind, order_id, amount, currency, status, reason, external_ref, recorded_by)
VALUES ('order_refund', $1, $2, $3, 'recorded', $4, $5, $6)
RETURNING *;

-- name: InsertPaymentNoticeRefund :one
-- A refund of a transfer no paid order owns. It has no order.
INSERT INTO payment_refund (kind, notice_id, amount, currency, status, reason, external_ref, recorded_by)
VALUES ('notice_refund', $1, $2, $3, 'recorded', $4, $5, $6)
RETURNING *;

-- name: GetPaymentRefund :one
SELECT * FROM payment_refund WHERE id = $1;

-- name: ListPaymentRefundsOfOrder :many
SELECT * FROM payment_refund WHERE kind = 'order_refund' AND order_id = $1 ORDER BY recorded_at ASC, id ASC;

-- name: ListPaymentRefundsOfNotice :many
SELECT * FROM payment_refund WHERE kind = 'notice_refund' AND notice_id = $1 ORDER BY recorded_at ASC, id ASC;

-- name: SumLivePaymentRefundsOfOrder :one
-- Recorded and completed refunds count against the order's total; canceled ones do not.
SELECT COALESCE(SUM(amount), 0)::bigint FROM payment_refund
WHERE kind = 'order_refund' AND order_id = $1 AND status IN ('recorded', 'completed');

-- name: SumCompletedPaymentRefundsOfOrder :one
SELECT COALESCE(SUM(amount), 0)::bigint FROM payment_refund
WHERE kind = 'order_refund' AND order_id = $1 AND status = 'completed';

-- name: SumLivePaymentRefundsOfNotice :one
SELECT COALESCE(SUM(amount), 0)::bigint FROM payment_refund
WHERE kind = 'notice_refund' AND notice_id = $1 AND status IN ('recorded', 'completed');

-- name: CompletePaymentRefund :one
-- Returns no row when the refund is not recorded. revoke_entitlement is staff's request;
-- entitlement_revoked is set later by MarkPaymentRefundEntitlementRevoked.
UPDATE payment_refund
SET status = 'completed', external_ref = sqlc.arg('external_ref'), completed_by = sqlc.arg('completed_by'),
    completed_at = now(), revoke_entitlement = sqlc.arg('revoke_entitlement'),
    reason = CASE WHEN sqlc.arg('keep_reason')::text = '' THEN reason
                  ELSE reason || E'\n' || sqlc.arg('keep_reason')::text END
WHERE id = sqlc.arg('id') AND status = 'recorded'
RETURNING *;

-- name: MarkPaymentRefundEntitlementRevoked :exec
UPDATE payment_refund SET entitlement_revoked = true WHERE id = $1;

-- name: CancelPaymentRefund :one
-- Returns no row when the refund is not recorded.
UPDATE payment_refund
SET status = 'canceled', canceled_by = sqlc.arg('canceled_by'), canceled_at = now()
WHERE id = sqlc.arg('id') AND status = 'recorded'
RETURNING *;

-- name: MarkBillingOrderRefunded :execrows
-- Changes only a paid order.
UPDATE billing_order SET status = 'refunded' WHERE id = $1 AND status = 'paid';

-- name: GetPaymentNoticeForUpdate :one
-- Locks the notice for the rest of the transaction, so two notice refunds cannot pass its amount.
SELECT * FROM payment_notice WHERE id = $1 FOR UPDATE;
