-- Settings safety L0a: when a configuration change was claimed for apply. "Stale" and "busy"
-- are judged from this time, not from the preview time (a preview may be claimed up to ten
-- minutes old). Additive; old rows stay NULL and fall back to created_at.
ALTER TABLE config_changes ADD COLUMN IF NOT EXISTS applied_at TIMESTAMPTZ;
