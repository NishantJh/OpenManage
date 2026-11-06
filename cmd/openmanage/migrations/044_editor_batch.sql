-- Undo from the settings editor history (plan.md pillar 7, C1e). Additive and re-runnable.
-- editor_batch marks a batch the administrator built in the settings editor, so only those
-- get a history Undo (batches made by fixes, roaming/fleet runs and auto channel have their
-- own undo). Rolling back to the older app leaves the column unused; Undo buttons disappear.
ALTER TABLE config_changes ADD COLUMN IF NOT EXISTS editor_batch BOOLEAN NOT NULL DEFAULT FALSE;
