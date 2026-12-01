-- managed_agent_pricing: the operator's commercial values, one row per effective
-- date. Every value column is nullable and has no
-- default: a row that lacks a value makes metering refuse to run, it never counts
-- as zero. A change is a new row with a later effective_from; an existing row is
-- never edited. Values are set by the operator, not in the code.
CREATE TABLE IF NOT EXISTS managed_agent_pricing (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    effective_from timestamptz NOT NULL,
    fx_vnd_per_usd numeric(14, 4),
    k numeric(10, 4),
    floor_vnd bigint CHECK (floor_vnd IS NULL OR floor_vnd >= 0),
    monthly_fee_vnd bigint CHECK (monthly_fee_vnd IS NULL OR monthly_fee_vnd >= 0),
    notice_days integer CHECK (notice_days IS NULL OR notice_days >= 0),
    state text NOT NULL DEFAULT 'scheduled' CHECK (state IN ('scheduled', 'active', 'superseded')),
    created_at timestamptz NOT NULL DEFAULT now()
);
