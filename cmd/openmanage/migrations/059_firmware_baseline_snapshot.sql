-- Firmware upgrades compare the configuration after a flash with the snapshot taken during
-- preparation, not with whichever snapshot happens to be newest. Additive and safe to re-run.
ALTER TABLE firmware_upgrades ADD COLUMN IF NOT EXISTS baseline_snapshot_id BIGINT REFERENCES config_snapshots(id) ON DELETE SET NULL;
