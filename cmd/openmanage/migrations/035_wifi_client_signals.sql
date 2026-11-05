-- Multi-AP signal collection and placement (plan.md Section 12, R2 and R3).
-- Additive and idempotent. An older app version ignores the new table and columns; rolling
-- back loses only the per-AP signals and the stored placement estimates, which refill within
-- a few polls. No MAC is stored here: rows are keyed by the same keyed hash as wifi_clients,
-- and the foreign key means clearing or pruning a client removes its signals too. Only clients
-- already known to wifi_clients (associated to an enrolled AP at least once) get rows, so
-- devices that merely probe near an AP are never recorded.
CREATE TABLE IF NOT EXISTS wifi_client_signals (
    client_key BYTEA NOT NULL REFERENCES wifi_clients(client_key) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    signal_dbm INTEGER NOT NULL,
    smoothed_dbm REAL NOT NULL,
    connected BOOLEAN NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('hostapd','usteer')),
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (client_key, device_id)
);
CREATE INDEX IF NOT EXISTS wifi_client_signals_observed_idx ON wifi_client_signals (observed_at);

-- The stored placement estimate. NULL means "not estimated yet": readers fall back to device_id.
ALTER TABLE wifi_client_state
    ADD COLUMN IF NOT EXISTS est_device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS est_confidence TEXT CHECK (est_confidence IN ('high','medium','low','associated-only')),
    ADD COLUMN IF NOT EXISTS est_since TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS est_candidate_device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS est_candidate_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS est_counted_at TIMESTAMPTZ;
