-- Each backup source keeps its own number of unpinned backups per device, so scheduled,
-- manual and before-a-change backups no longer push each other out. backup_retention
-- (migration 017) stays the scheduled limit. Existing rows: scheduled ones keep 'scheduled',
-- all others become 'manual' (their origin was not recorded). Pinned backups are never pruned.
-- Rollback: drop the columns; older code counts every unpinned backup against backup_retention
-- and may trim older ones at the next backup.
ALTER TABLE device_backups
    ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual'
        CHECK (source IN ('scheduled','manual','change'));
UPDATE device_backups SET source='scheduled' WHERE scheduled AND source='manual';
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS backup_retention_manual INTEGER NOT NULL DEFAULT 5
        CHECK (backup_retention_manual BETWEEN 1 AND 20),
    ADD COLUMN IF NOT EXISTS backup_retention_change INTEGER NOT NULL DEFAULT 5
        CHECK (backup_retention_change BETWEEN 1 AND 20);
