-- Internet health history (docs/dev/design/internet-health.md): one tiny ping sample per minute
-- per router to the gateway and two public hosts. Kept 7 days (about 30k rows per router), then
-- pruned. Additive and restart-safe. Rollback: an old app ignores the tables; history is lost
-- only if they are dropped.
CREATE TABLE IF NOT EXISTS internet_health_samples (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ts TIMESTAMPTZ NOT NULL,
    target TEXT NOT NULL,
    loss_pct SMALLINT NOT NULL,
    avg_ms REAL,
    jitter_ms REAL,
    PRIMARY KEY (device_id, target, ts)
);
CREATE INDEX IF NOT EXISTS internet_health_samples_ts_idx ON internet_health_samples (ts);

CREATE TABLE IF NOT EXISTS internet_health_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO internet_health_settings (id) VALUES (TRUE) ON CONFLICT DO NOTHING;
