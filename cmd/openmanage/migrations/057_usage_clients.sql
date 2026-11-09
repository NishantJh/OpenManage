-- Bandwidth tracking B1b (plan.md Section 13): per-client Wi-Fi bytes from the client poll.
-- Additive and restart-safe. Rows are keyed by the existing keyed MAC hash and cascade with
-- wifi_clients, so clearing or pruning a client removes its usage. No MAC is stored here.
-- Rollback: drop the two tables; older apps ignore them.

-- Last counter read per client per AP, the baseline for the next delta.
CREATE TABLE IF NOT EXISTS usage_client_counters (
    client_key BYTEA NOT NULL REFERENCES wifi_clients(client_key) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    up_bytes BIGINT NOT NULL,
    down_bytes BIGINT NOT NULL,
    read_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (client_key, device_id)
);

-- Bytes per client per clock hour (UTC), kept 30 days. up = sent by the client.
CREATE TABLE IF NOT EXISTS usage_client_hourly (
    client_key BYTEA NOT NULL REFERENCES wifi_clients(client_key) ON DELETE CASCADE,
    hour TIMESTAMPTZ NOT NULL,
    up_bytes BIGINT NOT NULL DEFAULT 0,
    down_bytes BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (client_key, hour)
);
CREATE INDEX IF NOT EXISTS usage_client_hourly_hour_idx ON usage_client_hourly(hour);
