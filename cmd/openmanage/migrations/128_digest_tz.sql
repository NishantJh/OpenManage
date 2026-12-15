-- Weekly digest day and hour follow this IANA zone (the browser's zone, saved with the
-- schedule). Empty keeps the old behaviour: the server clock. Rollback: drop the column; the
-- digest then uses the server clock again.
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS digest_tz TEXT NOT NULL DEFAULT '';
