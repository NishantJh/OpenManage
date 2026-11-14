-- Pillar 11 S2b: apply/undo needs a start time so a crashed run can be failed on read
-- without mistaking an old preview for a live one. Additive and restart-safe.
ALTER TABLE wifi_optimize_runs
    ADD COLUMN IF NOT EXISTS started_at TIMESTAMPTZ;
