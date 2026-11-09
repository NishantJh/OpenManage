-- Bandwidth tracking B1 (plan.md Section 13): per-interface byte counters rolled up hourly.
-- Additive and restart-safe. Off by default; no client data (per-client bytes come later).
-- Rollback: drop the two tables and the column; older apps ignore them.
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS usage_tracking_enabled BOOLEAN NOT NULL DEFAULT FALSE;

-- Last counter read per device interface, the baseline for the next delta.
CREATE TABLE IF NOT EXISTS usage_counters (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    iface TEXT NOT NULL,
    rx_bytes BIGINT NOT NULL,
    tx_bytes BIGINT NOT NULL,
    read_at TIMESTAMPTZ NOT NULL,
    is_wan BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (device_id, iface)
);

-- Bytes moved per device interface per clock hour (UTC), kept 30 days.
CREATE TABLE IF NOT EXISTS usage_hourly (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    iface TEXT NOT NULL,
    hour TIMESTAMPTZ NOT NULL,
    rx_bytes BIGINT NOT NULL DEFAULT 0,
    tx_bytes BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, iface, hour)
);
CREATE INDEX IF NOT EXISTS usage_hourly_hour_idx ON usage_hourly(hour);
