-- Per-room calibration and manual room pin (plan.md Section 12, R6).
-- Additive and idempotent. An older app version ignores the new table and columns; rolling
-- back loses only the calibration samples, the stored calibrated room and the pins (the map
-- falls back to the room of the strongest access point).
--
-- wifi_room_samples: one fingerprint per row, the smoothed signal each access point heard from
-- a device standing in the room (signals = {"<device id>": dBm}). A sample holds no client
-- identity and no MAC. Kept until the room is reset; at most 30 per room (the API drops the
-- oldest).
CREATE TABLE IF NOT EXISTS wifi_room_samples (
    id BIGSERIAL PRIMARY KEY,
    room_id TEXT NOT NULL CHECK (room_id ~ '^[A-Za-z0-9_-]{1,40}$'),
    room_name TEXT NOT NULL CHECK (char_length(room_name) BETWEEN 1 AND 60),
    signals JSONB NOT NULL CHECK (jsonb_typeof(signals) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS wifi_room_samples_room_idx ON wifi_room_samples (room_id, id DESC);

-- The calibrated room of a client, from the latest placement round. NULL: not matched, use the
-- room of the estimated access point.
ALTER TABLE wifi_client_state
    ADD COLUMN IF NOT EXISTS est_room_id TEXT CHECK (est_room_id IS NULL OR est_room_id ~ '^[A-Za-z0-9_-]{1,40}$');

-- A room the owner says the device usually lives in. Used only for the not-connected dot.
ALTER TABLE wifi_clients
    ADD COLUMN IF NOT EXISTS pinned_room_id TEXT CHECK (pinned_room_id IS NULL OR pinned_room_id ~ '^[A-Za-z0-9_-]{1,40}$');
