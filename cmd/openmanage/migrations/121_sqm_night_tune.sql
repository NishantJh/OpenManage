-- SQM night tune and "Find best settings" (docs/dev/design/one-button-setup.md section 7.5).
-- Night tune is opt-in per device and runs only while the tuner is in Auto mode. Each run
-- pauses SQM, measures the real line, tries a few rates and keeps the best, or puts the old
-- values back. Additive and restart-safe. Rollback: an old app ignores the columns and the
-- table; the history is lost only if the table is dropped.
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS night_tune BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS night_hour SMALLINT NOT NULL DEFAULT 3;
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS night_tz TEXT NOT NULL DEFAULT 'UTC';
ALTER TABLE sqm_tuner_settings ADD COLUMN IF NOT EXISTS night_by UUID REFERENCES users(id) ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS sqm_night_runs (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    trigger TEXT NOT NULL,
    status TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    prior_down_kbps INTEGER NOT NULL DEFAULT 0,
    prior_up_kbps INTEGER NOT NULL DEFAULT 0,
    base_down_mbps NUMERIC NOT NULL DEFAULT 0,
    base_up_mbps NUMERIC NOT NULL DEFAULT 0,
    base_bloat_ms INTEGER NOT NULL DEFAULT 0,
    chosen_down_kbps INTEGER NOT NULL DEFAULT 0,
    chosen_up_kbps INTEGER NOT NULL DEFAULT 0,
    candidates JSONB NOT NULL DEFAULT '[]'::jsonb,
    note TEXT NOT NULL DEFAULT '',
    started_by UUID REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS sqm_night_runs_device_idx ON sqm_night_runs (device_id, started_at DESC);
