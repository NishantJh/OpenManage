-- Bandwidth B2b (docs/bandwidth-b2-b3.md): per-device Internet totals from nlbwmon on the
-- device that owns the WAN. Additive and restart-safe. Keyed by the same keyed MAC hash as
-- wifi_clients but with no foreign key, so wired devices fit. No MAC is stored, only the
-- masked hint. Rollback: drop both tables; older apps ignore them.

-- Last counter read per device (client) per router, the baseline for the next delta.
CREATE TABLE IF NOT EXISTS usage_device_counters (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    client_key BYTEA NOT NULL,
    down_bytes BIGINT NOT NULL,
    up_bytes BIGINT NOT NULL,
    read_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (device_id, client_key)
);

-- Bytes per device per clock hour (UTC), kept 30 days. down = received by the home device.
CREATE TABLE IF NOT EXISTS usage_device_hourly (
    client_key BYTEA NOT NULL,
    hour TIMESTAMPTZ NOT NULL,
    mac_hint TEXT NOT NULL DEFAULT '',
    down_bytes BIGINT NOT NULL DEFAULT 0,
    up_bytes BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (client_key, hour)
);
CREATE INDEX IF NOT EXISTS usage_device_hourly_hour_idx ON usage_device_hourly(hour);
