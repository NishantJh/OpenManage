-- Restore-point label: why a backup was taken ("Before firmware 25.12.6", "Before HTTPS
-- certificate", ...). Empty for scheduled, manual and older backups (the UI derives the label
-- from source). Plain text, no secrets. Rollback: drop the column; older code ignores it.
ALTER TABLE device_backups ADD COLUMN IF NOT EXISTS reason TEXT NOT NULL DEFAULT '';
