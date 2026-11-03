-- DHCP reservation changes (plan.md Section 11, phase I3) reuse config_changes for the
-- per-device applying lock, preview expiry and history. The typed operation lives in its own
-- column so settings-batch code, which selects on batch_changes, never sees these rows.
-- The JSON holds the operation, section id, IPs, masked MAC hints, client-impact reasons and
-- one sealed blob (AES-GCM, device-bound) with names and full MACs; no plaintext MAC or name.
ALTER TABLE config_changes
    ADD COLUMN IF NOT EXISTS reservation_change JSONB;

COMMENT ON COLUMN config_changes.reservation_change IS
    'Typed DHCP reservation change (add, edit or remove of a dhcp host section); names and MACs are sealed; null for other changes';
