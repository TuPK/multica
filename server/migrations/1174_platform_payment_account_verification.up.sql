-- platform_payment_account: the test transfer that proves control of a version's bank
-- account before it is activated. verification_code holds a salted SHA-256 of the code
-- (never the code itself); verification_amount is the technical test amount in the
-- currency's smallest unit; verification_expires_at ends the code; verification_created_by
-- is the staff member who made the code (null when the system did), so the person who
-- confirms by hand can be required to be someone else. verified_at is set once, by the
-- matching transfer or by that confirmation, and verified_by names who or what set it
-- ("<provider>:<event id>" or "manual:<staff id>"). No index: the platform reads the few
-- versions that wait for activation.
ALTER TABLE platform_payment_account
    ADD COLUMN IF NOT EXISTS verification_code text,
    ADD COLUMN IF NOT EXISTS verification_amount bigint,
    ADD COLUMN IF NOT EXISTS verification_expires_at timestamptz,
    ADD COLUMN IF NOT EXISTS verification_created_by uuid,
    ADD COLUMN IF NOT EXISTS verified_at timestamptz,
    ADD COLUMN IF NOT EXISTS verified_by text;
