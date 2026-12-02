-- name: InsertPaymentRefund :one
INSERT INTO payment_refund (order_id, amount, currency, status, reason, external_ref, recorded_by)
VALUES ($1, $2, $3, 'recorded', $4, $5, $6)
RETURNING *;

-- name: GetPaymentRefund :one
SELECT * FROM payment_refund WHERE id = $1;

-- name: ListPaymentRefundsOfOrder :many
SELECT * FROM payment_refund WHERE order_id = $1 ORDER BY recorded_at ASC, id ASC;

-- name: SumLivePaymentRefundsOfOrder :one
-- Recorded and completed refunds count against the order's total; canceled ones do not.
SELECT COALESCE(SUM(amount), 0)::bigint FROM payment_refund
WHERE order_id = $1 AND status IN ('recorded', 'completed');

-- name: SumCompletedPaymentRefundsOfOrder :one
SELECT COALESCE(SUM(amount), 0)::bigint FROM payment_refund
WHERE order_id = $1 AND status = 'completed';

-- name: CompletePaymentRefund :one
-- Returns no row when the refund is not recorded.
UPDATE payment_refund
SET status = 'completed', external_ref = sqlc.arg('external_ref'), completed_by = sqlc.arg('completed_by'), completed_at = now()
WHERE id = sqlc.arg('id') AND status = 'recorded'
RETURNING *;

-- name: CancelPaymentRefund :one
-- Returns no row when the refund is not recorded.
UPDATE payment_refund
SET status = 'canceled', canceled_by = sqlc.arg('canceled_by'), canceled_at = now()
WHERE id = sqlc.arg('id') AND status = 'recorded'
RETURNING *;

-- name: MarkBillingOrderRefunded :execrows
-- Changes only a paid order.
UPDATE billing_order SET status = 'refunded' WHERE id = $1 AND status = 'paid';
