-- Auto channel by congestion (plan.md R9). Additive and re-runnable: three new tables, no
-- change to existing ones. The feature is off until an administrator turns it on and
-- acknowledges that channel changes briefly disconnect devices. Rolling back to an older
-- app leaves the tables unused (channels already changed stay as set; the history shows the
-- previous value). Dropping the tables loses only settings and history, not device
-- configuration.
CREATE TABLE IF NOT EXISTS wifi_auto_channel_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    allow_dfs BOOLEAN NOT NULL DEFAULT FALSE,
    quiet_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    quiet_start TEXT NOT NULL DEFAULT '00:00' CHECK (quiet_start ~ '^[0-2][0-9]:[0-5][0-9]$'),
    quiet_end TEXT NOT NULL DEFAULT '06:00' CHECK (quiet_end ~ '^[0-2][0-9]:[0-5][0-9]$'),
    acknowledged_by UUID REFERENCES users(id) ON DELETE SET NULL,
    acknowledged_at TIMESTAMPTZ,
    last_run_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO wifi_auto_channel_settings (id) VALUES (TRUE) ON CONFLICT DO NOTHING;

-- One row per radio: the stability memory between hourly checks and the last verdict.
CREATE TABLE IF NOT EXISTS wifi_channel_state (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    radio TEXT NOT NULL CHECK (radio ~ '^[A-Za-z0-9_@\[\]-]{1,48}$'),
    band TEXT NOT NULL,
    channel INTEGER,
    pending_target INTEGER NOT NULL DEFAULT 0,
    pending_count INTEGER NOT NULL DEFAULT 0,
    last_changed_at TIMESTAMPTZ,
    last_failed_at TIMESTAMPTZ,
    last_action TEXT NOT NULL DEFAULT '',
    last_reason TEXT NOT NULL DEFAULT '' CHECK (char_length(last_reason) <= 400),
    cost_now REAL,
    cost_best REAL,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, radio)
);

CREATE TABLE IF NOT EXISTS wifi_channel_changes (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    radio TEXT NOT NULL,
    band TEXT NOT NULL,
    from_channel TEXT NOT NULL,
    to_channel TEXT NOT NULL,
    cost_before REAL,
    cost_after REAL,
    reason TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 400),
    status TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 1024),
    kind TEXT NOT NULL DEFAULT 'auto' CHECK (kind IN ('auto', 'revert')),
    config_change_id BIGINT,
    reverted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS wifi_channel_changes_created_idx ON wifi_channel_changes (created_at DESC);
