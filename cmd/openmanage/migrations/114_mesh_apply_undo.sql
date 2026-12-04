-- Mesh undo (docs/dev/design/one-button-setup.md, lab 2026-12-04). Each node that a Wi-Fi mesh
-- apply configured keeps its old state (channel, old mesh interface, bridge STP) so the app can
-- restore it later. The state is JSON sealed with the server encryption key because it can hold
-- the old mesh key. Additive and re-runnable: an older app ignores the table; dropping it loses
-- only the ability to undo a mesh from the app, no device configuration.
CREATE TABLE IF NOT EXISTS mesh_apply_undo (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    undone_at TIMESTAMPTZ,
    state BYTEA NOT NULL
);

CREATE INDEX IF NOT EXISTS mesh_apply_undo_open_idx ON mesh_apply_undo (device_id, id DESC) WHERE undone_at IS NULL;
