-- Router apply and undo for a VLAN plan (V4, plan.md Section 10). One row is a previewed
-- set of UCI operations for the router; applying it uses the normal 60 second rpcd
-- rollback, a fresh read-back and confirmation. Undo replays the stored inverse. No
-- credentials or secrets are stored; the ops are section names, option names and values
-- from the previewed diff. Additive and restart-safe. Rollback: drop the table (apply
-- history only; applied configuration stays until undone on the device).
CREATE TABLE IF NOT EXISTS vlan_apply_runs (
    id BIGSERIAL PRIMARY KEY,
    vlan_id INTEGER NOT NULL CHECK (vlan_id BETWEEN 1 AND 4094),
    name TEXT NOT NULL DEFAULT '',
    preset TEXT NOT NULL DEFAULT '',
    router_device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    router_name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'previewed'
        CHECK (status IN ('previewed', 'applying', 'applied', 'failed', 'undoing', 'undone', 'rolled_back')),
    detail TEXT NOT NULL DEFAULT '',
    digests JSONB NOT NULL DEFAULT '{}'::jsonb,
    applied_digests JSONB NOT NULL DEFAULT '{}'::jsonb,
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

CREATE INDEX IF NOT EXISTS vlan_apply_runs_created_idx ON vlan_apply_runs (created_at DESC);

-- One router apply or undo may be live at a time; the application also checks this.
CREATE UNIQUE INDEX IF NOT EXISTS vlan_apply_runs_one_live ON vlan_apply_runs ((status)) WHERE status IN ('applying', 'undoing');
