-- Wi-Fi roaming profile runs (plan.md Section 12, phase R1). One row per combined preview,
-- apply or undo across the access points that carry one SSID. The per-access-point work is done
-- by ordinary settings batches in config_changes; this table keeps the plan, the backup of every
-- option the profile changes (old value or absent, in "entries") and the result of each access
-- point. SSIDs are not secret. Passphrases are never read or stored here.
-- Additive and restart-safe: older app versions never read this table, and dropping it loses only
-- the roaming-profile history and undo backups (not device configuration).
CREATE TABLE IF NOT EXISTS roaming_profile_runs (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('apply', 'undo')),
    ssid TEXT NOT NULL CHECK (char_length(ssid) BETWEEN 1 AND 64),
    status TEXT NOT NULL CHECK (status IN ('previewing', 'preparing', 'previewed', 'applying', 'applied', 'partial', 'failed', 'expired', 'nothing_to_do')),
    mobility_domain TEXT NOT NULL DEFAULT '',
    source_run_id BIGINT REFERENCES roaming_profile_runs(id) ON DELETE SET NULL,
    entries JSONB NOT NULL DEFAULT '[]'::jsonb,
    warnings JSONB NOT NULL DEFAULT '[]'::jsonb,
    detail TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    applied_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS roaming_profile_runs_created_idx
    ON roaming_profile_runs (created_at DESC, id DESC);

-- Only one run may apply at a time, so two access points never restart together.
CREATE UNIQUE INDEX IF NOT EXISTS roaming_profile_runs_one_applying_idx
    ON roaming_profile_runs ((TRUE)) WHERE status = 'applying';

COMMENT ON TABLE roaming_profile_runs IS
    'Wi-Fi roaming profile previews, applies and undos; entries hold per-AP before/after option values and results';
