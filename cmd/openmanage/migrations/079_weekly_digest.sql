-- Pillar 11 S4a: one weekly digest, scheduled by the server clock.
-- Additive and restart-safe; existing rows keep the digest off.
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS digest_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS digest_weekday INTEGER NOT NULL DEFAULT 1
        CHECK (digest_weekday BETWEEN 1 AND 7),
    ADD COLUMN IF NOT EXISTS digest_hour INTEGER NOT NULL DEFAULT 9
        CHECK (digest_hour BETWEEN 0 AND 23),
    ADD COLUMN IF NOT EXISTS digest_last_sent_at TIMESTAMPTZ;
