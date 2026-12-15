-- Auto channel change window: the app acts (active scans, channel changes) only inside this
-- local-time window; outside it, it only observes. window_tz '' = not chosen yet (server zone).
ALTER TABLE wifi_auto_channel_settings
    ADD COLUMN IF NOT EXISTS window_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS window_start TEXT NOT NULL DEFAULT '02:00' CHECK (window_start ~ '^[0-2][0-9]:[0-5][0-9]$'),
    ADD COLUMN IF NOT EXISTS window_end TEXT NOT NULL DEFAULT '05:00' CHECK (window_end ~ '^[0-2][0-9]:[0-5][0-9]$'),
    ADD COLUMN IF NOT EXISTS window_tz TEXT NOT NULL DEFAULT '';
