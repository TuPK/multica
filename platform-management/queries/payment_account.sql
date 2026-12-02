-- The bank accounts that receive transfers for orders (table platform_payment_account).
-- A row is never updated in place: a change is a new row with the next version. Every
-- statement names the id or the state it acts on, so a stale caller changes nothing.

-- name: CountPaymentAccounts :one
SELECT count(*) FROM platform_payment_account;

-- name: SamplePaymentAccount :one
-- The newest row, for the start check that the key opens what is stored.
SELECT * FROM platform_payment_account
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: InsertPaymentAccount :one
-- Always inserts a version that waits for activation.
INSERT INTO platform_payment_account (
    id, version, state, currency, bank_bin, bank_short_name,
    account_number_sealed, account_name_sealed, key_id, account_last4, fingerprint,
    created_by, change_reason
) VALUES (
    sqlc.arg('id'), sqlc.arg('version'), 'pending_activation', sqlc.arg('currency'), sqlc.arg('bank_bin'), sqlc.arg('bank_short_name'),
    sqlc.arg('account_number_sealed'), sqlc.arg('account_name_sealed'), sqlc.arg('key_id'), sqlc.arg('account_last4'), sqlc.arg('fingerprint'),
    sqlc.arg('created_by'), sqlc.arg('change_reason')
)
RETURNING *;

-- name: GetPaymentAccount :one
SELECT * FROM platform_payment_account
WHERE id = $1;

-- name: GetActivePaymentAccount :one
SELECT * FROM platform_payment_account
WHERE currency = $1 AND state = 'active';

-- name: ListPaymentAccounts :many
SELECT * FROM platform_payment_account
ORDER BY created_at DESC, id DESC;

-- name: ActivatePaymentAccount :execrows
-- Matches nothing unless the row still waits for activation. The caller retires the
-- currency's current active row first: one active row per currency is a unique index.
UPDATE platform_payment_account
SET state = 'active', activated_by = sqlc.arg('activated_by'), activated_at = now()
WHERE id = sqlc.arg('id') AND state = 'pending_activation';

-- name: RetirePaymentAccount :execrows
-- Matches nothing unless the row is active.
UPDATE platform_payment_account
SET state = 'retired', retired_at = now()
WHERE id = $1 AND state = 'active';
