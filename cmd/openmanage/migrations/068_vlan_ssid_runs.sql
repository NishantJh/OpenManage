-- VLAN Wi-Fi mapping (V5b, plan.md Section 10). One previewed run adds a new SSID as
-- one wifi-iface section per radio on one AP, mapped to the VLAN interface created by V5a.
-- The passphrase is sealed at rest (never in ops/changes/responses except once when
-- generated), and the operations use a placeholder that is replaced only while staging on
-- the device. Additive and restart-safe. Rollback: drop the table (history only); the
-- sealed passphrase disappears with it and applied SSIDs stay until undone on the device.
CREATE TABLE IF NOT EXISTS vlan_ssid_runs (
    id BIGSERIAL PRIMARY KEY,
    ap_apply_id BIGINT NOT NULL REFERENCES vlan_ap_apply_runs(id) ON DELETE CASCADE,
    ap_device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ap_name TEXT NOT NULL DEFAULT '',
    vlan_id INTEGER NOT NULL CHECK (vlan_id BETWEEN 1 AND 4094),
    name TEXT NOT NULL DEFAULT '',
    ssid TEXT NOT NULL,
    generated BOOLEAN NOT NULL DEFAULT FALSE,
    secret_ciphertext BYTEA,
    status TEXT NOT NULL DEFAULT 'previewed'
        CHECK (status IN ('previewed', 'applying', 'applied', 'failed', 'undoing', 'undone', 'expired')),
    detail TEXT NOT NULL DEFAULT '',
    guards JSONB NOT NULL DEFAULT '{}'::jsonb,
    applied_guards JSONB NOT NULL DEFAULT '{}'::jsonb,
    ops JSONB NOT NULL DEFAULT '[]'::jsonb,
    undo_ops JSONB NOT NULL DEFAULT '[]'::jsonb,
    changes JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    undone_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS vlan_ssid_runs_created_idx ON vlan_ssid_runs (created_at DESC);

-- One live Wi-Fi mapping change at a time across all APs.
CREATE UNIQUE INDEX IF NOT EXISTS vlan_ssid_runs_one_live ON vlan_ssid_runs ((true)) WHERE status IN ('applying', 'undoing');
