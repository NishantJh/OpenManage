-- E4 bot-created guest networks (docs/guest-wifi.md). Per-device opt-in for the bot
-- (off by default) and one row per created shared guest network, so the cap, the 4 h
-- unused rule and the 24 h maximum can be enforced. The passphrase stays sealed in
-- shared_wifi_secrets through the existing E5 path; no secret is stored here. Additive
-- and restart-safe: an old app ignores both tables; a rollback loses only the bot
-- history and the opt-in flags, not any device state.
CREATE TABLE IF NOT EXISTS guest_bot_device_settings (
    device_id   UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    allow_create BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS guest_bot_networks (
    id           BIGSERIAL PRIMARY KEY,
    run_id       BIGINT NOT NULL REFERENCES guest_network_runs(id) ON DELETE CASCADE,
    device_id    UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ssid         TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at   TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    removed_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS guest_bot_networks_live_idx ON guest_bot_networks (device_id, removed_at);
