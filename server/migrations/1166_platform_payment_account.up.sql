-- platform_payment_account: the bank account that receives bank transfers for
-- subscription orders. The platform writes and reads it; nothing in Multica reads it.
-- Each change is a new row with the next version, never an update in place: a row
-- starts as pending_activation, becomes active, and ends as retired.
-- The account number and the account name are sealed with AES-256-GCM under a key
-- held outside the database (key_id says which); account_last4 and fingerprint (an
-- HMAC of the number) let the platform show a masked value and detect a changed number
-- without opening the sealed columns.
-- No primary key and no foreign keys: the unique indexes are migrations 1168 (id) and
-- 1169 (one active row per currency). created_by and activated_by name staff members,
-- validated by the platform.
CREATE TABLE IF NOT EXISTS platform_payment_account (
    id uuid NOT NULL,
    version int NOT NULL,
    state text NOT NULL,
    currency text NOT NULL,
    bank_bin text NOT NULL,
    bank_short_name text NOT NULL,
    account_number_sealed bytea NOT NULL,
    account_name_sealed bytea NOT NULL,
    key_id int NOT NULL,
    account_last4 text NOT NULL,
    fingerprint text NOT NULL,
    created_by uuid NOT NULL,
    activated_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    activated_at timestamptz,
    retired_at timestamptz,
    change_reason text NOT NULL,
    CONSTRAINT platform_payment_account_state_check CHECK (state IN ('pending_activation', 'active', 'retired'))
);
