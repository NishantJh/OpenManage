-- Shared guest network (E5, docs/guest-wifi.md). One run row per preview, apply or removal:
-- entries hold the per-device plan (radios and section names, never the passphrase, which is
-- sealed in shared_wifi_secrets). Additive and restart-safe: an old app ignores the table; a
-- rollback to it loses only the history rows, not any device state.
CREATE TABLE IF NOT EXISTS guest_network_runs (
    id          BIGSERIAL PRIMARY KEY,
    status      TEXT NOT NULL,
    ssid        TEXT NOT NULL,
    entries     JSONB NOT NULL,
    detail      TEXT NOT NULL DEFAULT '',
    created_by  UUID,
    applied_by  UUID,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    undone      BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS guest_network_runs_status_idx ON guest_network_runs (status, id DESC);
