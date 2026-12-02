-- platform_payment_account: who approved a version before activation. A version that
-- changes where customers send money needs a system administrator other than its
-- creator; single_admin_assumed marks the approval of a creator who was the only active
-- system administrator, so the audit trail shows the rule was relaxed. No index.
ALTER TABLE platform_payment_account
    ADD COLUMN IF NOT EXISTS approved_by uuid,
    ADD COLUMN IF NOT EXISTS approved_at timestamptz,
    ADD COLUMN IF NOT EXISTS single_admin_assumed boolean NOT NULL DEFAULT false;
