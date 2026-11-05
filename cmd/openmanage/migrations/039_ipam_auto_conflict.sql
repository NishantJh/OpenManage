-- Opt-in automatic IPAM conflict rule (plan.md Section 11, phase I3b). Additive and
-- re-runnable: two new tables, no change to an existing table.
--
-- ipam_auto_rules: one row per DHCP host, written only when an administrator saves the rule.
-- No row means the rule is off. The action is the only thing it may do: add a reservation
-- (default) or narrow the DHCP pool at an edge.
--
-- ipam_auto_changes: one row per (router, address, device) the rule has looked at: waiting,
-- applied, failed or undone. It is the in-app notification list, the idempotence record (an
-- undone or failed row is not retried until an administrator re-enables it) and the undo
-- handle (change_id points at the config_changes row that did the work). The device is kept
-- as a keyed digest (mac_key) and a masked hint; the full MAC is never stored here. The
-- sealed names and MACs of the change itself stay in config_changes.reservation_change.
CREATE TABLE IF NOT EXISTS ipam_auto_rules (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    action TEXT NOT NULL DEFAULT 'reservation' CHECK (action IN ('reservation', 'pool_exclusion')),
    notify_destination_id UUID REFERENCES chat_destinations(id) ON DELETE SET NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ipam_auto_changes (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ip TEXT NOT NULL,
    mac_key TEXT NOT NULL,
    mac_hint TEXT NOT NULL,
    rule TEXT NOT NULL CHECK (rule IN ('reservation', 'pool_exclusion')),
    status TEXT NOT NULL CHECK (status IN ('confirming', 'waiting', 'applying', 'applied', 'rolled_back', 'failed', 'undoing', 'undone')),
    detail TEXT NOT NULL DEFAULT '',
    seen_count INTEGER NOT NULL DEFAULT 0,
    last_seen_at TIMESTAMPTZ,
    change_id BIGINT REFERENCES config_changes(id) ON DELETE SET NULL,
    undo_change_id BIGINT REFERENCES config_changes(id) ON DELETE SET NULL,
    attempted_at TIMESTAMPTZ,
    notified_for TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    applied_at TIMESTAMPTZ,
    undone_at TIMESTAMPTZ,
    undone_by UUID REFERENCES users(id) ON DELETE SET NULL,
    UNIQUE (device_id, ip, mac_key)
);

CREATE INDEX IF NOT EXISTS ipam_auto_changes_device_idx ON ipam_auto_changes (device_id, created_at DESC);

COMMENT ON TABLE ipam_auto_changes IS
    'Automatic IPAM conflict rule log (I3b): notification list, no-retry memory and undo handle; MAC kept only as keyed digest and masked hint';

-- One row per automatic change actually attempted on a router. The daily cap counts these, so
-- re-enabling an address (which keeps its item) can never reset the count.
CREATE TABLE IF NOT EXISTS ipam_auto_attempts (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    attempted_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS ipam_auto_attempts_device_idx ON ipam_auto_attempts (device_id, attempted_at DESC);
