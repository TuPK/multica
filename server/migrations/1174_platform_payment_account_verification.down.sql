ALTER TABLE platform_payment_account
    DROP COLUMN IF EXISTS verified_by,
    DROP COLUMN IF EXISTS verified_at,
    DROP COLUMN IF EXISTS verification_created_by,
    DROP COLUMN IF EXISTS verification_expires_at,
    DROP COLUMN IF EXISTS verification_amount,
    DROP COLUMN IF EXISTS verification_code;
