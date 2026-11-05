-- IPAM notes and labels per address (plan.md Section 11, phase I4). Additive and re-runnable:
-- one new table. Rows are free text kept only in OpenManage; nothing is written to a device.
-- Rolling back to the older app leaves the table unused (notes are not shown); dropping it
-- loses only the notes.
CREATE TABLE IF NOT EXISTS ipam_notes (
    ip TEXT PRIMARY KEY CHECK (char_length(ip) <= 15),
    label TEXT NOT NULL DEFAULT '' CHECK (char_length(label) <= 60),
    note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (label <> '' OR note <> '')
);
