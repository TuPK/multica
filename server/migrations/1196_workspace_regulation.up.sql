-- The register version a workspace has seen (profession packs, spec 4.3). A squad that depends on a register
-- gets its row when it is installed; the job that follows a newer version moves the row forward and flags the
-- work the change touches. No foreign keys: the job checks each workspace it writes.
CREATE TABLE IF NOT EXISTS workspace_regulation (
    workspace_id UUID NOT NULL,
    regulation_id TEXT NOT NULL,
    version TEXT NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
