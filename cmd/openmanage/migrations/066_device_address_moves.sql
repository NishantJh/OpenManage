-- W1 management-address moves. A pending row is written before the device address changes
-- and resolved in the same transaction that updates devices.address, so a server restart
-- between uci confirm and the inventory update can be reconciled: if the device answers at
-- the new address with its pinned key the address is adopted, otherwise the old one stays.
CREATE TABLE IF NOT EXISTS device_address_moves (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    from_address TEXT NOT NULL,
    to_address TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending','confirmed','failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS device_address_moves_device_idx ON device_address_moves (device_id, state);
