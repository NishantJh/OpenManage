-- 802.11k neighbour sharing (nrsyncd) and usteer steering (docs/wifi.md decision 7, 7b, 7c).
-- Additive and restart-safe; rollback loses only usteer settings, setup status, and tuning history.

CREATE TABLE IF NOT EXISTS wifi_usteer_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    band_steering BOOLEAN NOT NULL DEFAULT FALSE,
    ask_to_move BOOLEAN NOT NULL DEFAULT FALSE,
    hard_kick BOOLEAN NOT NULL DEFAULT FALSE,
    hard_kick_acknowledged_by UUID REFERENCES users(id) ON DELETE SET NULL,
    hard_kick_acknowledged_at TIMESTAMPTZ,
    auto_tune BOOLEAN NOT NULL DEFAULT FALSE,
    roam_scan_snr INTEGER NOT NULL DEFAULT 25 CHECK (roam_scan_snr BETWEEN 15 AND 45),
    roam_trigger_snr INTEGER NOT NULL DEFAULT 20 CHECK (roam_trigger_snr BETWEEN 10 AND 35),
    min_snr INTEGER NOT NULL DEFAULT 0 CHECK (min_snr BETWEEN 0 AND 25),
    band_steering_min_snr INTEGER NOT NULL DEFAULT -60 CHECK (band_steering_min_snr BETWEEN -80 AND -45),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_auto_tune_at TIMESTAMPTZ
);

INSERT INTO wifi_usteer_settings (id) VALUES (TRUE) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS wifi_usteer_setup (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'partial', 'failed')),
    usteer_installed BOOLEAN NOT NULL DEFAULT FALSE,
    usteer_running BOOLEAN NOT NULL DEFAULT FALSE,
    nrsyncd_installed BOOLEAN NOT NULL DEFAULT FALSE,
    nrsyncd_running BOOLEAN NOT NULL DEFAULT FALSE,
    config_applied BOOLEAN NOT NULL DEFAULT FALSE,
    detail TEXT NOT NULL DEFAULT '',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS wifi_usteer_tuning_history (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL CHECK (source IN ('suggestion', 'auto_tune', 'manual', 'undo')),
    setting TEXT NOT NULL,
    old_value TEXT NOT NULL,
    new_value TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    trouble_before DOUBLE PRECISION,
    status TEXT NOT NULL DEFAULT 'applied' CHECK (status IN ('applied', 'undone', 'rolled_back')),
    undone_by_id BIGINT REFERENCES wifi_usteer_tuning_history(id) ON DELETE SET NULL,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS wifi_usteer_tuning_created ON wifi_usteer_tuning_history (created_at DESC, id DESC);
