-- OB5 SQM tuner settings (docs/one-button-setup.md 7.4). Ask is the default; Auto is
-- opt-in per device and never turns itself on. Scheduled tests are opt-in and never run on
-- a metered line. The tuner's rate changes go through the normal settings batch, so they
-- are audited and undoable without a second history table.
CREATE TABLE IF NOT EXISTS sqm_tuner_settings (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    mode TEXT NOT NULL DEFAULT 'ask' CHECK (mode IN ('ask', 'auto')),
    scheduled_tests BOOLEAN NOT NULL DEFAULT FALSE,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
