-- Optional physical port count and uplink wiring per device, used by the Usage device cards
-- and the Network page. Port count 0 means "auto": show only ports OpenManage can read.
-- Uplink kind is auto/router/switch; name/port describe a switch the app cannot discover.
CREATE TABLE IF NOT EXISTS device_port_counts (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    port_count INT NOT NULL CHECK (port_count BETWEEN 0 AND 96),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS device_uplinks (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    kind TEXT NOT NULL DEFAULT 'auto' CHECK (kind IN ('auto','router','switch')),
    name TEXT NOT NULL DEFAULT '',
    port TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL
);
