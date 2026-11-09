-- Bandwidth usage, phase B1 (docs/bandwidth-design.md, plan.md Section 13). Additive and
-- re-runnable: two settings columns and four new tables. The whole feature is off by
-- default. An older app ignores the columns and tables; rolling back loses only the usage
-- history, not any device configuration.
--
-- usage_samples/usage_client_samples keep the raw cumulative counters and the delta computed
-- since the previous read. A counter reset (reboot, or a client moving to another AP) is
-- stored as the new value, never a negative delta. Raw rows are kept 7 days.
-- usage_hourly/usage_client_hourly are the 30-day rollups the Usage page reads.
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS usage_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS usage_interval_seconds INTEGER NOT NULL DEFAULT 300
        CHECK (usage_interval_seconds BETWEEN 60 AND 3600);

CREATE TABLE IF NOT EXISTS usage_samples (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    iface TEXT NOT NULL,
    ts TIMESTAMPTZ NOT NULL,
    rx_bytes BIGINT NOT NULL,
    tx_bytes BIGINT NOT NULL,
    rx_delta BIGINT NOT NULL DEFAULT 0,
    tx_delta BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, iface, ts)
);
CREATE INDEX IF NOT EXISTS usage_samples_ts_idx ON usage_samples (ts);

CREATE TABLE IF NOT EXISTS usage_client_samples (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    client_key BYTEA NOT NULL,
    ts TIMESTAMPTZ NOT NULL,
    rx_bytes BIGINT NOT NULL,
    tx_bytes BIGINT NOT NULL,
    rx_delta BIGINT NOT NULL DEFAULT 0,
    tx_delta BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, client_key, ts)
);
CREATE INDEX IF NOT EXISTS usage_client_samples_ts_idx ON usage_client_samples (ts);

CREATE TABLE IF NOT EXISTS usage_hourly (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    iface TEXT NOT NULL,
    hour TIMESTAMPTZ NOT NULL,
    rx_bytes BIGINT NOT NULL DEFAULT 0,
    tx_bytes BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, iface, hour)
);
CREATE INDEX IF NOT EXISTS usage_hourly_hour_idx ON usage_hourly (hour);

CREATE TABLE IF NOT EXISTS usage_client_hourly (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    client_key BYTEA NOT NULL,
    hour TIMESTAMPTZ NOT NULL,
    rx_bytes BIGINT NOT NULL DEFAULT 0,
    tx_bytes BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, client_key, hour)
);
CREATE INDEX IF NOT EXISTS usage_client_hourly_hour_idx ON usage_client_hourly (hour);

COMMENT ON TABLE usage_samples IS
    'B1 raw interface counters: cumulative rx/tx and the delta since the previous sample; 7 days';
COMMENT ON TABLE usage_client_samples IS
    'B1 raw per-client Wi-Fi counters keyed by the existing client_key hash; 7 days';
COMMENT ON TABLE usage_hourly IS
    'B1 hourly interface bytes; 30 days';
COMMENT ON TABLE usage_client_hourly IS
    'B1 hourly per-client Wi-Fi bytes; 30 days';
