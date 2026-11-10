-- A failed or partial template run leaves its pre-apply backup pinned. A person can
-- acknowledge the run, which unpins the backup and stamps who did it and when.
ALTER TABLE template_runs ADD COLUMN IF NOT EXISTS backup_released_at TIMESTAMPTZ;
ALTER TABLE template_runs ADD COLUMN IF NOT EXISTS backup_released_by UUID REFERENCES users(id) ON DELETE SET NULL;
