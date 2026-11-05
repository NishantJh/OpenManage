-- Best-practice fix undo (plan.md pillar 7, C1d). Additive and re-runnable: two nullable
-- columns on config_changes. fix_code marks a settings batch that came from a best-practice
-- fix; undo_of marks the batch that restores it. Rolling back to the older app leaves both
-- unused (fixes still work, the Undo button just does not show).
ALTER TABLE config_changes
    ADD COLUMN IF NOT EXISTS fix_code TEXT,
    ADD COLUMN IF NOT EXISTS undo_of BIGINT REFERENCES config_changes(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS config_changes_undo_of_idx ON config_changes (undo_of) WHERE undo_of IS NOT NULL;
