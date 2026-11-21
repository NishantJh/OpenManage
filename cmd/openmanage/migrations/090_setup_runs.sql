-- One-button setup (OB1/OB2): one row per "Set up this access point" apply. The row holds the
-- stages and what happened in each, never a secret: the Wi-Fi password lives in server memory for
-- the run and reaches the device only through the settings engine. One run per device at a time.
CREATE TABLE IF NOT EXISTS setup_runs (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    role TEXT NOT NULL DEFAULT 'ap',
    status TEXT NOT NULL DEFAULT 'applying' CHECK (status IN ('applying', 'done', 'partial', 'failed')),
    detail TEXT NOT NULL DEFAULT '',
    stages JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS setup_runs_one_applying ON setup_runs (device_id) WHERE status = 'applying';
CREATE INDEX IF NOT EXISTS setup_runs_device ON setup_runs (device_id, created_at DESC);
