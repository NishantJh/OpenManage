-- DHCP cleanup (plan.md Section 11, "Check my DHCP"): when was each device last seen on the
-- network. Used only to suggest removing reservations for devices that have not been seen for a
-- long time. Additive and restart-safe. mac_key is a keyed hash of the MAC, so the table reveals
-- nothing without OPENMANAGE_ENCRYPTION_KEY; no MAC is stored. Rollback: drop the table; older
-- apps ignore it and only the stale-device suggestion is lost.
CREATE TABLE IF NOT EXISTS ipam_mac_seen (
    mac_key TEXT PRIMARY KEY,
    first_seen TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
