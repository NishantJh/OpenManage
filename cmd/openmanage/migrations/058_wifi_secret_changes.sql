-- Wi-Fi passphrase writes (pillar 7, S4). The new and old passphrases are sealed with
-- AES-256-GCM and bound to the change, the side (new/old) and the device. Both columns
-- are cleared when the change finishes or expires, so no passphrase outlives the change.
CREATE TABLE IF NOT EXISTS wifi_secret_changes (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    section TEXT NOT NULL,
    ssid TEXT NOT NULL,
    options TEXT[] NOT NULL,
    generated BOOLEAN NOT NULL DEFAULT FALSE,
    new_ciphertext BYTEA,
    old_ciphertext BYTEA,
    status TEXT NOT NULL CHECK (status IN ('previewed','applying','applied','rolled_back','failed','expired')),
    detail TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS wifi_secret_changes_device_idx ON wifi_secret_changes (device_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS wifi_secret_changes_one_applying_idx ON wifi_secret_changes (device_id) WHERE status='applying';
