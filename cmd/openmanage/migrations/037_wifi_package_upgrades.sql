-- R1b: typed, audited replacement of the basic wpad build by the full one on one access
-- point. Additive: a new table and indexes only. An older app version ignores the table;
-- dropping it later loses only the job history, never device state.
-- Package-manager output is never stored; checks hold fixed, sanitized text.
CREATE TABLE IF NOT EXISTS wifi_package_upgrades (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    old_package TEXT NOT NULL DEFAULT '',
    old_version TEXT NOT NULL DEFAULT '',
    new_package TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed', 'rolled_back', 'cancelled')),
    step TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    checks JSONB NOT NULL DEFAULT '[]',
    overlay_free_kb BIGINT NOT NULL DEFAULT 0,
    tmp_free_kb BIGINT NOT NULL DEFAULT 0,
    staged_new_kb BIGINT NOT NULL DEFAULT 0,
    staged_old_kb BIGINT NOT NULL DEFAULT 0,
    cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
    swap_started_at TIMESTAMPTZ,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS wifi_package_upgrades_one_running_per_device
    ON wifi_package_upgrades (device_id) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS wifi_package_upgrades_device_idx ON wifi_package_upgrades (device_id, created_at DESC);
