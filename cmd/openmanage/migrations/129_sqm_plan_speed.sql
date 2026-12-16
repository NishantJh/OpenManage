-- Speeds the ISP sells (kbit/s), entered by the owner, used as a sanity check on the SQM speed
-- test: a reading above the plan is capped, one far below it never lowers a rate on its own.
-- Additive. Rollback: an old app ignores the columns; no data is lost.
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS plan_down_kbps INTEGER NOT NULL DEFAULT 0
    CHECK (plan_down_kbps = 0 OR plan_down_kbps BETWEEN 1000 AND 100000000);
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS plan_up_kbps INTEGER NOT NULL DEFAULT 0
    CHECK (plan_up_kbps = 0 OR plan_up_kbps BETWEEN 1000 AND 100000000);
