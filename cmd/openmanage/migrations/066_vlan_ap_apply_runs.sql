-- Access-point apply for a VLAN plan (V5, plan.md Section 10). One row is a previewed set
-- of UCI operations for one AP: tagged uplink/VLAN section and an address-less interface
-- (an SSID attaches in V5b/V7). Apply and undo use the same 60 second rollback, fresh
-- read-back and confirmation as V4. Additive and restart-safe. Rollback: drop the table
-- (history only; applied configuration stays until undone on the device).
CREATE TABLE IF NOT EXISTS vlan_ap_apply_runs (
    id BIGSERIAL PRIMARY KEY,
    vlan_id INTEGER NOT NULL CHECK (vlan_id BETWEEN 1 AND 4094),
    name TEXT NOT NULL DEFAULT '',
    preset TEXT NOT NULL DEFAULT '',
    ap_device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ap_name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'previewed'
        CHECK (status IN ('previewed', 'applying', 'applied', 'failed', 'undoing', 'undone', 'rolled_back')),
    detail TEXT NOT NULL DEFAULT '',
    guards JSONB NOT NULL DEFAULT '{}'::jsonb,
    applied_guards JSONB NOT NULL DEFAULT '{}'::jsonb,
    ops JSONB NOT NULL DEFAULT '[]'::jsonb,
    undo_ops JSONB NOT NULL DEFAULT '[]'::jsonb,
    changes JSONB NOT NULL DEFAULT '[]'::jsonb,
    findings JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    undone_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS vlan_ap_apply_runs_created_idx ON vlan_ap_apply_runs (created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS vlan_ap_apply_runs_one_live ON vlan_ap_apply_runs ((status)) WHERE status IN ('applying', 'undoing');
