ALTER TABLE platform_payment_account
    DROP COLUMN IF EXISTS single_admin_assumed,
    DROP COLUMN IF EXISTS approved_at,
    DROP COLUMN IF EXISTS approved_by;
