-- How many configuration snapshots to keep per device, separate from backup_retention
-- (device backup archives live in another table). Default 100 matches the old fixed cap.
-- A lower value takes effect the next time a snapshot is stored. Rollback: drop the column;
-- older code falls back to its fixed cap of 100.
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS snapshot_retention INTEGER NOT NULL DEFAULT 100
        CHECK (snapshot_retention BETWEEN 5 AND 500);
