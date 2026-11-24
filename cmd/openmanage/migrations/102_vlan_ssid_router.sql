-- VLAN SSID mapping (E / Phase 1): allow router-only VLAN SSIDs without an AP apply
-- run, and record V7 move-existing-SSID metadata (mode, existing_section).
-- Additive and restart-safe. Rollback: safe on schema only after removing rows with
-- ap_apply_id IS NULL.
ALTER TABLE vlan_ssid_runs ALTER COLUMN ap_apply_id DROP NOT NULL;

ALTER TABLE vlan_ssid_runs
    ADD COLUMN IF NOT EXISTS router_apply_id BIGINT REFERENCES vlan_apply_runs(id) ON DELETE CASCADE;

ALTER TABLE vlan_ssid_runs
    ADD COLUMN IF NOT EXISTS mode TEXT NOT NULL DEFAULT 'new';

ALTER TABLE vlan_ssid_runs
    ADD COLUMN IF NOT EXISTS existing_section TEXT NOT NULL DEFAULT '';
