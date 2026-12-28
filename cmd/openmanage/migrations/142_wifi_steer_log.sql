-- Every 5 GHz steering decision: asked and answered, or why a client was not asked. It also drives
-- the wait between asks. Kept 7 days. Keyed by the hashed client key. Rolling back only loses this
-- history. wifi_band_steer (migration 140) is no longer used.
CREATE TABLE IF NOT EXISTS wifi_steer_log (
    id BIGSERIAL PRIMARY KEY,
    at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    client_key BYTEA NOT NULL,
    decision TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    signal_dbm INTEGER
);

CREATE INDEX IF NOT EXISTS wifi_steer_log_client ON wifi_steer_log (client_key, id DESC);
CREATE INDEX IF NOT EXISTS wifi_steer_log_at ON wifi_steer_log (at);
