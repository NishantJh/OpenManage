-- Zigbee room presence hints from Home Assistant (plan.md Section 12, R7). Additive and idempotent.
-- Stored as read-only presence hints only; never used for Wi-Fi room calibration fingerprints.
CREATE TABLE IF NOT EXISTS ha_zigbee_hints (
    entity_id TEXT PRIMARY KEY CHECK (char_length(entity_id) BETWEEN 1 AND 160),
    area_id TEXT NOT NULL REFERENCES ha_areas (area_id) ON DELETE CASCADE,
    device_name TEXT NOT NULL CHECK (char_length(device_name) <= 100),
    sensor_kind TEXT NOT NULL CHECK (sensor_kind IN ('occupancy', 'motion', 'presence', 'zigbee')),
    occupied BOOLEAN NOT NULL DEFAULT FALSE,
    last_changed TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS ha_zigbee_hints_area_idx ON ha_zigbee_hints (area_id);
