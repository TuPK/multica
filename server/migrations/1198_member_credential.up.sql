-- A professional credential a workspace member declares (profession packs, spec 7.1). The member declares it
-- themselves; an owner or admin confirms it, and only a confirmed, unrevoked, unexpired credential of the right
-- kind may complete work that a squad marks with a sign-off. No foreign keys: the service checks the workspace
-- and the member before it writes.
CREATE TABLE IF NOT EXISTS member_credential (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    user_id UUID NOT NULL,
    kind TEXT NOT NULL,
    number TEXT NOT NULL,
    issuer TEXT NOT NULL DEFAULT '',
    valid_until DATE,
    confirmed_by UUID,
    confirmed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ
);
