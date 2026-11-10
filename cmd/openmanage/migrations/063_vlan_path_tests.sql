-- Tagged-path test (V3, plan.md Section 10). One previewed test writes a temporary VLAN
-- interface on the router and one access point for at most 60 seconds, pings across, then
-- rolls both devices back. The row keeps the previewed diff, the ports and the result; no
-- credentials or secrets are stored. Additive and restart-safe. Rollback: drop the table
-- (test history only; devices are already rolled back by their own 60 s timers).
CREATE TABLE IF NOT EXISTS vlan_path_tests (
    id BIGSERIAL PRIMARY KEY,
    vlan_id INTEGER NOT NULL CHECK (vlan_id BETWEEN 1 AND 4094),
    router_device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ap_device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    router_name TEXT NOT NULL DEFAULT '',
    ap_name TEXT NOT NULL DEFAULT '',
    router_port TEXT NOT NULL DEFAULT '',
    ap_port TEXT NOT NULL DEFAULT '',
    router_digest TEXT NOT NULL DEFAULT '',
    ap_digest TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'previewed'
        CHECK (status IN ('previewed', 'running', 'passed', 'failed', 'blocked')),
    cleanup TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    findings JSONB NOT NULL DEFAULT '[]'::jsonb,
    router_changes JSONB NOT NULL DEFAULT '[]'::jsonb,
    ap_changes JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS vlan_path_tests_created_idx ON vlan_path_tests (created_at DESC);

-- At most one temporary path test may be live at a time, so two tests cannot stage
-- conflicting sections on the same devices.
CREATE UNIQUE INDEX IF NOT EXISTS vlan_path_tests_one_running ON vlan_path_tests ((status)) WHERE status = 'running';
