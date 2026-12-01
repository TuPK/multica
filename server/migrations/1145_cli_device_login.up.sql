-- Device-code sign-in for the delegora CLI. The CLI asks for a code, shows a
-- short user code, and the signed-in user approves it on the web. No browser
-- callback to the CLI machine is needed, so it works over SSH and across
-- machines. device_code_hash stores only a hash of the secret the CLI polls
-- with. user_id is set on approval; no foreign key, per the database rules.
CREATE TABLE cli_device_login (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_code_hash TEXT NOT NULL,
    user_code TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'consumed')),
    user_id UUID,
    client_name TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
