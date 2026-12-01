-- AE1 (docs/handoffs/ext-ao-easy.md): one row per "prepare a fresh device" run. The public
-- setup key goes into the command; the private half is sealed here and used only by AE2's
-- discovery. The row is deleted at adopt or after one hour. Additive and restart-safe.
CREATE TABLE IF NOT EXISTS first_contact_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'ap' CHECK (role IN ('ap','router')),
    address_mode TEXT NOT NULL CHECK (address_mode IN ('follow','static')),
    public_key TEXT NOT NULL,
    private_key_ciphertext BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    adopted_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS first_contact_runs_expires_idx ON first_contact_runs(expires_at);
CREATE INDEX IF NOT EXISTS first_contact_runs_user_open_idx
    ON first_contact_runs(user_id, role, address_mode, created_at DESC)
    WHERE adopted_at IS NULL;
