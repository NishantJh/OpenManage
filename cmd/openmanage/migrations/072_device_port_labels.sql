-- Optional human notes per physical port ("Living room TV", "Office uplink"), so the
-- Network page can say what is plugged into each port. Purely display metadata: nothing is
-- read from or written to a device from it. Additive and idempotent; an older app ignores
-- the table. Rolling back loses only the notes.
CREATE TABLE IF NOT EXISTS device_port_labels (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    port TEXT NOT NULL CHECK (port ~ '^[A-Za-z0-9_.@:-]{1,32}$'),
    label TEXT NOT NULL CHECK (char_length(label) BETWEEN 1 AND 80),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    PRIMARY KEY (device_id, port)
);
