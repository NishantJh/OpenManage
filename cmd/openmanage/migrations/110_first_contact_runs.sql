-- AE1 (docs/handoffs/ext-ao-easy.md): one row per "prepare a fresh device" run. The public
-- setup key goes into the command; the private half is sealed here and used only by AE2's
-- discovery. The row is deleted at adopt or after one hour. Additive and restart-safe.
CREATE TABLE IF NOT EXISTS first_contact_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    address_mode TEXT NOT NULL CHECK (address_mode IN ('follow','static')),
    public_key TEXT NOT NULL,
    private_key_ciphertext BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    adopted_at TIMESTAMPTZ,
    device_id UUID REFERENCES devices(id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS first_contact_runs_expires_idx ON first_contact_runs(expires_at);
