-- Home Assistant placement hints (plan.md Section 12, R7). Additive and idempotent. Rolling back
-- loses only the saved Home Assistant API settings, the area mapping and the anchor list; the
-- map falls back to the calibration the owner made by hand.
--
-- ha_api_settings: one row. The read-only API token is sealed (instance key, AAD bound to this
-- setting) and never returned by the API.
CREATE TABLE IF NOT EXISTS ha_api_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    url TEXT NOT NULL DEFAULT '' CHECK (char_length(url) <= 300),
    ca_pem TEXT NOT NULL DEFAULT '' CHECK (char_length(ca_pem) <= 16384),
    token_ciphertext BYTEA,
    last_status TEXT NOT NULL DEFAULT '' CHECK (last_status IN ('', 'ok', 'error')),
    last_message TEXT NOT NULL DEFAULT '' CHECK (char_length(last_message) <= 300),
    last_sync_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO ha_api_settings (id) VALUES (TRUE) ON CONFLICT (id) DO NOTHING;

-- Each Home Assistant area, mapped once to a floor plan room (NULL: not mapped).
CREATE TABLE IF NOT EXISTS ha_areas (
    area_id TEXT PRIMARY KEY CHECK (char_length(area_id) BETWEEN 1 AND 100),
    name TEXT NOT NULL CHECK (char_length(name) <= 100),
    room_id TEXT CHECK (room_id IS NULL OR room_id ~ '^[A-Za-z0-9_-]{1,40}$')
);

-- Home Assistant devices that have an area and a hardware address. Only the keyed hash of the
-- address is kept (the same key the Wi-Fi client list uses), never the address itself.
CREATE TABLE IF NOT EXISTS ha_anchors (
    mac_key BYTEA PRIMARY KEY,
    area_id TEXT NOT NULL REFERENCES ha_areas (area_id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(name) <= 100),
    excluded BOOLEAN NOT NULL DEFAULT FALSE
);

-- An anchor's fingerprint lives in the R6 samples table, one row per anchor, refreshed while the
-- device is connected. NULL: a fingerprint made by pressing Calibrate.
ALTER TABLE wifi_room_samples ADD COLUMN IF NOT EXISTS anchor_key BYTEA;
CREATE UNIQUE INDEX IF NOT EXISTS wifi_room_samples_anchor_idx ON wifi_room_samples (anchor_key) WHERE anchor_key IS NOT NULL;
