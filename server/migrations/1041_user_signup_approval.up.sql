-- Operator approval of accounts created by public signup. Existing rows take the
-- default 'approved', so every account that exists before this migration keeps
-- its access; only accounts created by public signup start 'pending'.
-- approval_decided_by is a platform staff user id. No foreign key, per the
-- database rules; the decision is also written to the platform audit log.
ALTER TABLE "user"
    ADD COLUMN approval_status TEXT NOT NULL DEFAULT 'approved'
        CHECK (approval_status IN ('pending', 'approved', 'rejected')),
    ADD COLUMN approval_decided_at TIMESTAMPTZ,
    ADD COLUMN approval_decided_by UUID;
