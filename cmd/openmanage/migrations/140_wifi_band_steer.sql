-- What OpenManage knows about moving a Wi-Fi client to 5 GHz: when it was last seen or heard on
-- 5/6 GHz (so it can use it) and how often it was asked. Keyed by the hashed client key.
-- Rolling back only loses this history; OpenManage learns it again.
CREATE TABLE IF NOT EXISTS wifi_band_steer (
    client_key BYTEA PRIMARY KEY REFERENCES wifi_clients(client_key) ON DELETE CASCADE,
    seen_high_at TIMESTAMPTZ NOT NULL,
    high_signal_dbm INTEGER,
    asked_at TIMESTAMPTZ,
    asks INTEGER NOT NULL DEFAULT 0
);
