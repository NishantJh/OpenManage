-- Guest pass keys, step E3c (docs/guest-wifi-e3-design.md section 3). Additive and re-runnable:
-- one new table, no change to an existing table.
--
-- A row is one temporary key. The key itself is sealed (AES-256-GCM, AAD bound to the row id)
-- so the QR can be shown again before expiry; it is never stored in clear, logged or audited.
-- path and iface are captured when the key is created so the expiry job does not need a
-- fresh configuration snapshot.
--
-- Compatibility: an older app ignores the table. Rolling back loses the keys (and the QR
-- links), but the guest networks and the key files on the devices are untouched; keys already
-- in a device's psk file keep working until their expiry line is removed.
CREATE TABLE IF NOT EXISTS guest_pass_keys (
    id UUID PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    section TEXT NOT NULL,
    network TEXT NOT NULL,
    ssid TEXT NOT NULL DEFAULT '',
    path TEXT NOT NULL,
    iface TEXT NOT NULL,
    key_ciphertext BYTEA NOT NULL,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    source TEXT NOT NULL DEFAULT 'ui' CHECK (source IN ('ui', 'bot')),
    chat_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    removed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS guest_pass_keys_live_idx ON guest_pass_keys (device_id, expires_at)
    WHERE removed_at IS NULL;

COMMENT ON TABLE guest_pass_keys IS
    'Temporary guest keys (E3c): sealed key material plus expiry; never stores the clear key in logs or audit';
