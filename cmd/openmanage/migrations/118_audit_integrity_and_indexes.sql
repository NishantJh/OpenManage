-- Stage 2 audit integrity and index additions (AUD-002, AUD-003, AUD-016, AUD-026).

-- Live lock row for direct synchronous device-write handlers (HTTPS cert, watchcat,
-- IGMP snooping, flow offload, avahi install) so claimDevice holds exclusion across SSH I/O.
CREATE TABLE IF NOT EXISTS device_direct_ops (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS device_direct_ops_one_live ON device_direct_ops (device_id);

-- Enforce single active run at the database level for VLAN phase 2 and shared guest network runs.
CREATE UNIQUE INDEX IF NOT EXISTS vlan2_runs_one_live
    ON vlan2_runs ((1)) WHERE status IN ('applying', 'undoing');
CREATE UNIQUE INDEX IF NOT EXISTS guest_network_runs_one_live
    ON guest_network_runs ((1)) WHERE status = 'applying';

-- Preserve target template_runs history when a template source device is deleted.
ALTER TABLE template_runs ALTER COLUMN source_id DROP NOT NULL;
ALTER TABLE template_runs DROP CONSTRAINT IF EXISTS template_runs_source_id_fkey;
ALTER TABLE template_runs ADD CONSTRAINT template_runs_source_id_fkey
    FOREIGN KEY (source_id) REFERENCES devices(id) ON DELETE SET NULL;

-- Missing foreign-key and hot-query indexes.
CREATE INDEX IF NOT EXISTS device_changes_snapshot_id_idx
    ON device_changes (snapshot_id) WHERE snapshot_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS firmware_upgrades_backup_id_idx
    ON firmware_upgrades (backup_id) WHERE backup_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS firmware_upgrades_baseline_snapshot_id_idx
    ON firmware_upgrades (baseline_snapshot_id) WHERE baseline_snapshot_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS usage_client_counters_device_id_idx
    ON usage_client_counters (device_id);
CREATE INDEX IF NOT EXISTS wifi_client_signals_device_id_idx
    ON wifi_client_signals (device_id);
CREATE INDEX IF NOT EXISTS ipam_auto_changes_change_id_idx
    ON ipam_auto_changes (change_id) WHERE change_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS ipam_auto_changes_undo_change_id_idx
    ON ipam_auto_changes (undo_change_id) WHERE undo_change_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS audit_events_resource_action_created_idx
    ON audit_events (resource_id, action, created_at DESC);
