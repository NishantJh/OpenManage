-- Night tune start hour can be learned from the WAN usage history (quiet hours), and the
-- "line is busy" limit can be set by an expert. Additive. Rollback: an old app ignores the
-- columns and keeps using night_hour and the automatic limit.
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS night_hour_auto BOOLEAN NOT NULL DEFAULT TRUE;
-- 0 = automatic (2 Mbit/s or 3% of the best line speed); otherwise the busy limit in kbit/s.
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS busy_limit_kbps INTEGER NOT NULL DEFAULT 0
    CHECK (busy_limit_kbps = 0 OR busy_limit_kbps BETWEEN 100 AND 1000000);
