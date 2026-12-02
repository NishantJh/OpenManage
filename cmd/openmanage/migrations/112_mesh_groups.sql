-- Mesh groups for the Add device wizard (docs/one-button-setup.md section 12, MJ1). A group is
-- a named set of APs that act as one Wi-Fi network; each member records its backhaul and, for a
-- wireless member, the parent AP. Additive and re-runnable: older app versions never read these
-- tables, and dropping them loses only the recorded choices, not any device configuration.
CREATE TABLE IF NOT EXISTS mesh_groups (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS mesh_group_members (
    group_id BIGINT NOT NULL REFERENCES mesh_groups(id) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    backhaul TEXT NOT NULL CHECK (backhaul IN ('wired', 'wifi')),
    parent_device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready')),
    added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (group_id, device_id)
);

CREATE INDEX IF NOT EXISTS mesh_group_members_device_idx ON mesh_group_members (device_id);

COMMENT ON TABLE mesh_groups IS
    'Named mesh groups recorded by the Add device wizard; the wizard writes no Wi-Fi setting';
COMMENT ON TABLE mesh_group_members IS
    'One row per AP in a mesh group: backhaul, wireless parent and setup status';
