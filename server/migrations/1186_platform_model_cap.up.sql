-- platform_model_cap: the spending caps of the model gateway, in micro-USD (1 000 000 = one US dollar).
-- kind 'global_daily' is the cap for all workspaces per UTC day; 'workspace_monthly_default' is the cap
-- per workspace per UTC month; 'workspace_monthly' overrides that default for one workspace. Rows of the
-- first two kinds carry the nil UUID as workspace_id. A cap that has no row is not configured, and the
-- gateway then refuses every request.
-- No primary key and no foreign keys: the unique index is migration 1187. The workspace is validated by the platform.
CREATE TABLE IF NOT EXISTS platform_model_cap (
    kind text NOT NULL CHECK (kind IN ('global_daily', 'workspace_monthly_default', 'workspace_monthly')),
    workspace_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    cap_micro_usd bigint NOT NULL CHECK (cap_micro_usd > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'workspace_monthly') = (workspace_id <> '00000000-0000-0000-0000-000000000000'))
);
