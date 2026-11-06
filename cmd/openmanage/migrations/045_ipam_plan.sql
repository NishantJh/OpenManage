-- IPAM address plan (plan.md Section 11, phase I5, Ask mode). Additive and re-runnable: two
-- new tables, no change to an existing table.
--
-- ipam_plan_roles: named address ranges per DHCP host (for example "servers" .21-.50).
-- ipam_plan_tags: which client holds which role. The client is stored as a keyed digest of
-- its MAC address (never the MAC itself); mac_hint is the masked vendor prefix for display.
--
-- Compatibility: an older app ignores both tables. Rolling back keeps the rows unused;
-- dropping the tables loses only the plan, never device data.
CREATE TABLE IF NOT EXISTS ipam_plan_roles (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (name ~ '^[a-z0-9][a-z0-9 _-]{0,23}$'),
    range_start TEXT NOT NULL,
    range_end TEXT NOT NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, name)
);

CREATE TABLE IF NOT EXISTS ipam_plan_tags (
    device_id UUID NOT NULL,
    mac_digest TEXT NOT NULL CHECK (char_length(mac_digest) = 64),
    role TEXT NOT NULL,
    mac_hint TEXT NOT NULL DEFAULT '',
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, mac_digest),
    FOREIGN KEY (device_id, role) REFERENCES ipam_plan_roles(device_id, name) ON DELETE CASCADE ON UPDATE CASCADE
);
