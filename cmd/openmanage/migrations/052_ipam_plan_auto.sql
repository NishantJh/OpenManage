-- IPAM address plan, Auto mode (plan.md Section 11, phase I5). Additive and re-runnable:
-- two new tables, no change to an existing table.
--
-- ipam_plan_auto: the per-router opt-in. No row means off. It can only reserve the address a
-- tagged client already uses, and only when that address is inside the client's role range,
-- so a connected device is never moved. Devices outside their range still wait for a person
-- to review the proposal (Ask mode).
--
-- ipam_plan_auto_changes: one row per (router, address, device) the rule acted on. It is the
-- no-retry memory (a failed or rolled-back change is not tried again) and the notification
-- list. The device is kept as a keyed digest and a masked hint; the full MAC is never stored
-- here. The sealed reservation values stay in config_changes.
CREATE TABLE IF NOT EXISTS ipam_plan_auto (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    notify_destination_id UUID REFERENCES chat_destinations(id) ON DELETE SET NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ipam_plan_auto_changes (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ip TEXT NOT NULL,
    mac_key TEXT NOT NULL,
    mac_hint TEXT NOT NULL,
    role TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('applying', 'applied', 'failed', 'rolled_back')),
    detail TEXT NOT NULL DEFAULT '',
    change_id BIGINT REFERENCES config_changes(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (device_id, ip, mac_key)
);

CREATE INDEX IF NOT EXISTS ipam_plan_auto_changes_device_idx ON ipam_plan_auto_changes (device_id, created_at DESC);

COMMENT ON TABLE ipam_plan_auto IS
    'Per-router opt-in for IPAM address-plan Auto mode (I5); no row means off';
COMMENT ON TABLE ipam_plan_auto_changes IS
    'Address-plan Auto mode log (I5): no-retry memory and notification list; MAC kept only as keyed digest and masked hint';
