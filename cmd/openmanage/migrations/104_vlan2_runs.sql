-- VLAN phase 2 (docs/vlans.md V9 and V10): one row per preview, apply or undo of the
-- opt-in mDNS reflector or an AP-local guest zone. Operations, guards and changes are
-- stored like the V4/V5 runs; a guest passphrase is sealed in secret_ciphertext and never
-- stored in the row's plan. Additive and restart-safe: an old app ignores the table; a
-- rollback to it loses only the history rows, not any device state.
CREATE TABLE IF NOT EXISTS vlan2_runs (
    id                BIGSERIAL PRIMARY KEY,
    kind              TEXT NOT NULL CHECK (kind IN ('mdns', 'ap_guest')),
    device_id         UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    device_name       TEXT NOT NULL,
    network           TEXT NOT NULL,
    vlan_id           INTEGER NOT NULL DEFAULT 0,
    subnet            TEXT NOT NULL DEFAULT '',
    ssid              TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL,
    detail            TEXT NOT NULL DEFAULT '',
    guards            JSONB NOT NULL DEFAULT '{}'::jsonb,
    applied_guards    JSONB NOT NULL DEFAULT '{}'::jsonb,
    ops               JSONB NOT NULL DEFAULT '[]'::jsonb,
    undo_ops          JSONB NOT NULL DEFAULT '[]'::jsonb,
    changes           JSONB NOT NULL DEFAULT '[]'::jsonb,
    findings          JSONB NOT NULL DEFAULT '[]'::jsonb,
    secret_ciphertext BYTEA,
    created_by        UUID,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at        TIMESTAMPTZ NOT NULL,
    started_at        TIMESTAMPTZ,
    finished_at       TIMESTAMPTZ,
    undone_at         TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS vlan2_runs_status_idx ON vlan2_runs (kind, status, id DESC);
