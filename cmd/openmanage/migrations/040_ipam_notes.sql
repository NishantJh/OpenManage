-- Manual notes and labels per IP address (plan.md Section 11, phase I4). Additive and
-- re-runnable: one new table, no change to an existing table.
--
-- One row per (router, address): the router is the DHCP host whose subnet contains the
-- address. label is a short tag and note is free text (plain text, rendered escaped). Both
-- are user-entered and may hold personal data, so they are never logged or written to
-- audit events; the audit trail records only the action, the address and the router.
--
-- Compatibility: an older app version ignores the table. Rolling back to it keeps the rows
-- but they are not shown; dropping the table loses only the notes, never device data.
CREATE TABLE IF NOT EXISTS ipam_notes (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    ip TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, ip),
    CHECK (char_length(label) <= 40),
    CHECK (char_length(note) <= 500),
    CHECK (label <> '' OR note <> '')
);

COMMENT ON TABLE ipam_notes IS
    'Manual IPAM notes (I4): free text may contain personal data; never log it or copy it into audit events';
