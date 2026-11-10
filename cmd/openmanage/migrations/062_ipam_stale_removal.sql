-- Opt-in automatic removal of stale DHCP reservations (plan.md Section 11). Off by default.
-- ipam_stale_rules: one row per DHCP host, written only when an administrator saves it; no row
-- means off. days is how long a device must be unseen (see ipam_mac_seen, migration 060).
-- The rule logs into the existing ipam_auto_changes table (notification list, no-retry memory
-- and undo handle), so its CHECK on rule is widened to allow 'stale_removal'.
-- Additive and restart-safe. Rollback: an older app ignores the new table; delete rows with
-- rule='stale_removal' before re-adding the old CHECK. Removed reservations stay undoable
-- from the Addresses page while their config_changes record exists.
CREATE TABLE IF NOT EXISTS ipam_stale_rules (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    days INTEGER NOT NULL DEFAULT 60 CHECK (days BETWEEN 7 AND 730),
    notify_destination_id UUID REFERENCES chat_destinations(id) ON DELETE SET NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE ipam_auto_changes DROP CONSTRAINT IF EXISTS ipam_auto_changes_rule_check;
ALTER TABLE ipam_auto_changes ADD CONSTRAINT ipam_auto_changes_rule_check
    CHECK (rule IN ('reservation', 'pool_exclusion', 'stale_removal'));
