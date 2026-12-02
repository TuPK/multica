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

-- name: LockPaymentAccountCurrency :exec
-- Serializes the writers of one currency until the transaction ends: the next version
-- number, activation and retirement. Taken before any row lock, so no two writers wait
-- on each other in opposite orders.
SELECT pg_advisory_xact_lock(hashtextextended('platform_payment_account/' || sqlc.arg('currency')::text, 0));

-- name: NextPaymentAccountVersion :one
SELECT (COALESCE(max(version), 0) + 1)::int FROM platform_payment_account
WHERE currency = $1;

-- name: GetPaymentAccountForUpdate :one
SELECT * FROM platform_payment_account
WHERE id = $1
FOR UPDATE;

-- name: ApprovePaymentAccount :execrows
-- Matches nothing unless the row still waits for activation and has no approval.
UPDATE platform_payment_account
SET approved_by = sqlc.arg('approved_by'), approved_at = now(), single_admin_assumed = sqlc.arg('single_admin_assumed')
WHERE id = sqlc.arg('id') AND state = 'pending_activation' AND approved_at IS NULL;

-- name: RetirePendingPaymentAccount :execrows
-- Withdraws a version that was never activated. Matches nothing unless the row still
-- waits for activation.
UPDATE platform_payment_account
SET state = 'retired', retired_at = now()
WHERE id = $1 AND state = 'pending_activation';

-- name: CountPendingOrdersOnPaymentAccount :one
-- Pending orders whose transfer instructions came from this account.
SELECT count(*) FROM billing_order o
JOIN billing_order_payment_account l ON l.order_id = o.id
WHERE l.payment_account_id = $1 AND o.status = 'pending';

-- name: ListActiveSystemAdmins :many
-- The staff who receive notices of a payment account change and who can approve one:
-- active system administrators whose account is not suspended.
SELECT s.user_id, u.email FROM platform_staff s
JOIN "user" u ON u.id = s.user_id
LEFT JOIN platform_account pa ON pa.user_id = s.user_id
WHERE s.revoked_at IS NULL
  AND s.role = 'system_admin'
  AND COALESCE(pa.status, 'active') = 'active'
ORDER BY u.email, s.user_id;

-- name: InsertBillingOrderPaymentAccount :exec
-- Records the version an order's transfer instructions come from. Runs in the
-- transaction that inserts the order. One row per order: the primary key refuses a second.
INSERT INTO billing_order_payment_account (order_id, payment_account_id, payment_account_version)
VALUES (sqlc.arg('order_id'), sqlc.arg('payment_account_id'), sqlc.arg('payment_account_version'));

-- name: ListPaymentAccountsOfOrders :many
-- The exact version each order was linked to, whatever its state is now: an order keeps
-- the instructions of a version that was retired after the order was created. An order
-- without a link row has no entry.
SELECT l.order_id, sqlc.embed(a)
FROM billing_order_payment_account l
JOIN platform_payment_account a ON a.id = l.payment_account_id AND a.version = l.payment_account_version
WHERE l.order_id = ANY(sqlc.arg('order_ids')::uuid[]);

-- name: SetPaymentAccountVerification :execrows
-- Stores the hash of a new verification code and replaces any earlier one. Matches
-- nothing unless the row waits for activation and has not been verified.
UPDATE platform_payment_account
SET verification_code = sqlc.arg('verification_code'),
    verification_amount = sqlc.arg('verification_amount'),
    verification_expires_at = now() + make_interval(secs => sqlc.arg('ttl_seconds')::double precision),
    verification_created_by = sqlc.narg('verification_created_by')
WHERE id = sqlc.arg('id') AND state = 'pending_activation' AND verified_at IS NULL;

-- name: ListPaymentAccountsAwaitingTransfer :many
-- Versions whose verification code can still be matched by a transfer. The few rows
-- that wait for activation; the caller compares the code hash.
SELECT * FROM platform_payment_account
WHERE state = 'pending_activation'
  AND verified_at IS NULL
  AND verification_code IS NOT NULL
  AND verification_expires_at > now()
ORDER BY created_at, id;

-- name: GetPaymentAccountVerifiedBy :one
-- The version that a provider event verified, so a repeat of the event changes nothing.
SELECT * FROM platform_payment_account
WHERE verified_by = $1
LIMIT 1;

-- name: MarkPaymentAccountVerified :execrows
-- Sets verified_at once and drops the code, so a code works one time. Matches nothing
-- unless the row still waits for activation, is unverified and carries an unexpired
-- code with this hash.
UPDATE platform_payment_account
SET verified_at = now(), verified_by = sqlc.arg('verified_by'), verification_code = NULL
WHERE id = sqlc.arg('id')
  AND state = 'pending_activation'
  AND verified_at IS NULL
  AND verification_code = sqlc.arg('verification_code')
  AND verification_expires_at > now();
