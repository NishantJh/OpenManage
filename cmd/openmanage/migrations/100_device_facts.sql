-- Connections C9 (docs/connections.md section 4): one row per device with its own LAN MAC, the
-- fact readers used to look up per request. Model, release, radios and port counts stay in their
-- existing owners (device_records, device_port_counts); this table does not copy them. Additive
-- and restart-safe. The status poll and Refresh are the only writers; readers read this row
-- instead of scanning an ARP table.
CREATE TABLE IF NOT EXISTS device_facts (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    mac TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    read_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Backfill: a device MAC from the ARP rows the topology reads already stored, matched by the
-- device's management address. A missing or malformed MAC stays empty, never guessed. Safe to
-- run twice; a row already written by the poll is kept.
INSERT INTO device_facts (device_id, mac, source, read_at, updated_at)
SELECT d.id, lower(r.fields->>'mac'), 'backfill', r.read_at, NOW()
FROM devices d
JOIN device_records r ON r.device_id = d.id AND r.category = 'network' AND r.entity = 'arp' AND r.key = d.address
WHERE r.fields->>'mac' ~ '^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$'
ON CONFLICT (device_id) DO UPDATE SET
    mac = COALESCE(NULLIF(device_facts.mac,''), EXCLUDED.mac),
    read_at = CASE WHEN device_facts.mac = '' THEN EXCLUDED.read_at ELSE device_facts.read_at END,
    updated_at = NOW();
