-- Shared settings and fleet preview (plan.md Section 14, slice S1). shared_settings holds the
-- profile: one curated setting key with a value and a scope (all devices, a role, or one device).
-- shared_settings_runs holds fleet previews, applies and undos; the per-device work is done by
-- ordinary settings batches in config_changes. No secrets are stored: S1 allows only safe keys.
-- Additive and restart-safe: older app versions never read these tables. Dropping them loses only
-- the profile and the undo backups, never device configuration.
CREATE TABLE IF NOT EXISTS shared_settings (
    key TEXT NOT NULL CHECK (char_length(key) BETWEEN 1 AND 64),
    scope_kind TEXT NOT NULL CHECK (scope_kind IN ('all', 'role', 'device')),
    scope_ref TEXT NOT NULL DEFAULT '' CHECK (char_length(scope_ref) <= 64),
    value TEXT NOT NULL CHECK (char_length(value) <= 2048),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (key, scope_kind, scope_ref)
);

CREATE TABLE IF NOT EXISTS shared_settings_runs (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('apply', 'undo')),
    status TEXT NOT NULL CHECK (status IN ('previewing', 'preparing', 'previewed', 'applying', 'applied', 'partial', 'failed', 'expired', 'nothing_to_do')),
    source_run_id BIGINT REFERENCES shared_settings_runs(id) ON DELETE SET NULL,
    entries JSONB NOT NULL DEFAULT '[]'::jsonb,
    warnings JSONB NOT NULL DEFAULT '[]'::jsonb,
    detail TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    applied_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS shared_settings_runs_created_idx
    ON shared_settings_runs (created_at DESC, id DESC);

-- Only one fleet run may apply at a time.
CREATE UNIQUE INDEX IF NOT EXISTS shared_settings_runs_one_applying_idx
    ON shared_settings_runs ((TRUE)) WHERE status = 'applying';
