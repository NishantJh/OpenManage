-- Configurable roam-history retention (plan.md Section 8). Additive and re-runnable: one new
-- column on monitoring_settings, default 30 days (the previous fixed value), 1 to 365 days.
-- Rolling back to an older app leaves the column unused and the old fixed 30 days applies;
-- dropping it loses only the chosen value.
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS roam_history_days INTEGER NOT NULL DEFAULT 30
        CHECK (roam_history_days BETWEEN 1 AND 365);
