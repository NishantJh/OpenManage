-- Store review R2: remember which snapshot and which parser version a device's typed config
-- records were built from, so records are rebuilt when either differs (docs/device-data.md).
-- Additive; an older binary ignores both columns.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS records_snapshot_id BIGINT;
ALTER TABLE devices ADD COLUMN IF NOT EXISTS records_version INTEGER NOT NULL DEFAULT 0;
