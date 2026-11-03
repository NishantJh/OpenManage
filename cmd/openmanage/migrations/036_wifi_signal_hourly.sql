-- Hourly signal summaries for the roaming advisor (plan.md Section 12, R5).
-- Additive and idempotent. One row per tracked client, AP and clock hour. No MAC is stored:
-- rows use the same keyed client hash as wifi_clients, and the foreign keys mean clearing a
-- client or removing an AP removes its summaries too. Only clients already known to
-- wifi_clients get rows. min/max are exact; the median is read from a fixed 61-bucket
-- histogram (2 dB buckets from -120 to 0 dBm), so a row has a constant size however many
-- polls an hour holds. Rows are purged after 30 days with the roaming history. An older app
-- version ignores the table; rolling back loses only the advisor's evidence, which refills
-- from new polls.
CREATE TABLE IF NOT EXISTS wifi_signal_hourly (
    client_key BYTEA NOT NULL REFERENCES wifi_clients(client_key) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    hour TIMESTAMPTZ NOT NULL,
    samples INTEGER NOT NULL CHECK (samples > 0),
    connected_samples INTEGER NOT NULL CHECK (connected_samples >= 0 AND connected_samples <= samples),
    min_dbm INTEGER NOT NULL CHECK (min_dbm BETWEEN -120 AND 0),
    max_dbm INTEGER NOT NULL CHECK (max_dbm BETWEEN -120 AND 0),
    histogram INTEGER[] NOT NULL CHECK (array_length(histogram, 1) = 61),
    PRIMARY KEY (client_key, device_id, hour)
);
CREATE INDEX IF NOT EXISTS wifi_signal_hourly_hour_idx ON wifi_signal_hourly (hour);
