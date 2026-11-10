-- Which local port carries a device's uplink. For the router this is the WAN/upstream port
-- (it has no uplink to the rest of the network); for an access point it is the LAN port
-- that goes to the router or switch, usually the bridge.
ALTER TABLE device_uplinks ADD COLUMN IF NOT EXISTS local_port TEXT NOT NULL DEFAULT '';
