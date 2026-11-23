-- Wi-Fi network on-times and temporary pause schedules (plan.md Section 12, R10). Additive and idempotent.
-- Schedules run autonomously on each enrolled access point carrying the SSID via one tagged root crontab block.
CREATE TABLE IF NOT EXISTS wifi_schedules (
    ssid TEXT PRIMARY KEY CHECK (char_length(ssid) BETWEEN 1 AND 32),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    windows JSONB NOT NULL DEFAULT '[]'::jsonb,
    paused_until TIMESTAMPTZ,
    updated_by UUID REFERENCES users (id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS wifi_schedule_applies (
    ssid TEXT NOT NULL REFERENCES wifi_schedules (ssid) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('ok', 'failed', 'removed')),
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 300),
    clock_warning TEXT NOT NULL DEFAULT '' CHECK (char_length(clock_warning) <= 300),
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (ssid, device_id)
);
