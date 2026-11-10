-- Manual inventory of external switches. OpenManage cannot discover or configure them,
-- so this only records what an administrator declares. Name, address, port count and
-- notes are metadata; no credential is stored here.
CREATE TABLE IF NOT EXISTS network_switches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    address TEXT NOT NULL DEFAULT '',
    port_count INT NOT NULL DEFAULT 0 CHECK (port_count BETWEEN 0 AND 128),
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
