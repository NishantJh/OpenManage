-- Fleet-shared Wi-Fi network (pillar 7, F2). The profile entry lives in shared_settings
-- with a key like wifi-network:<base64 ssid>:<band>; its passphrase is sealed here and
-- never returned by the API. Per-device applies reuse wifi_secret_changes, extended with
-- the new SSID/encryption and the run that requested them.
CREATE TABLE IF NOT EXISTS shared_wifi_secrets (
    profile_key TEXT PRIMARY KEY,
    ciphertext BYTEA NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS shared_wifi_runs (
    id BIGSERIAL PRIMARY KEY,
    status TEXT NOT NULL CHECK (status IN ('previewing','previewed','applying','applied','partial','failed','expired')),
    entries JSONB NOT NULL DEFAULT '[]',
    warnings JSONB NOT NULL DEFAULT '[]',
    detail TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS shared_wifi_runs_created_idx ON shared_wifi_runs (created_at DESC, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS shared_wifi_runs_one_applying_idx ON shared_wifi_runs ((TRUE)) WHERE status='applying';

ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS new_ssid TEXT;
ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS new_encryption TEXT;
ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS fleet_run_id BIGINT REFERENCES shared_wifi_runs(id) ON DELETE SET NULL;
