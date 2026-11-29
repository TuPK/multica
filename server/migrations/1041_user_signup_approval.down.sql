ALTER TABLE "user"
    DROP COLUMN IF EXISTS approval_decided_by,
    DROP COLUMN IF EXISTS approval_decided_at,
    DROP COLUMN IF EXISTS approval_status;
