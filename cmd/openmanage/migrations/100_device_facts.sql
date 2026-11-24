-- Connections C9 (docs/connections.md section 4): one row per device with the facts other
-- features used to look up per request, including the device's own LAN MAC. Additive and
-- restart-safe. The status poll and the firmware inventory are the only writers; readers read
-- this row instead of scanning an ARP table.
CREATE TABLE IF NOT EXISTS device_facts (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    mac TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    board TEXT NOT NULL DEFAULT '',
    release TEXT NOT NULL DEFAULT '',
    distribution TEXT NOT NULL DEFAULT '',
    revision TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL DEFAULT '',
    arch TEXT NOT NULL DEFAULT '',
    package_manager TEXT NOT NULL DEFAULT '',
    port_count INT NOT NULL DEFAULT 0,
    radio_count INT NOT NULL DEFAULT 0,
    source TEXT NOT NULL DEFAULT '',
    read_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Backfill 1: what is already stored about each device, plus its user-set port count and the
-- radios it reported. Safe to run twice (ON CONFLICT keeps the newer writer's row).
INSERT INTO device_facts (device_id, model, board, release, distribution, revision, target, arch,
    package_manager, port_count, radio_count, source, read_at, updated_at)
SELECT d.id,
    COALESCE(r.fields->>'model', ''), COALESCE(r.fields->>'board', ''),
    COALESCE(r.fields->>'release', ''), COALESCE(r.fields->>'distribution', ''),
    COALESCE(r.fields->>'revision', ''), COALESCE(r.fields->>'target', ''),
    COALESCE(r.fields->>'arch', ''), COALESCE(r.fields->>'package_manager', ''),
    COALESCE(pc.port_count, 0),
    (SELECT COUNT(*) FROM device_records w WHERE w.device_id = d.id AND w.category = 'wifi' AND w.entity = 'radio state'),
    'backfill', NOW(), NOW()
FROM devices d
LEFT JOIN device_records r ON r.device_id = d.id AND r.category = 'device' AND r.entity = 'device' AND r.key = 'device'
LEFT JOIN device_port_counts pc ON pc.device_id = d.id
ON CONFLICT (device_id) DO NOTHING;

-- Backfill 2: a device MAC from the ARP rows the topology reads already stored, matched by the
-- device's management address. A missing or malformed MAC stays empty, never guessed.
UPDATE device_facts f
SET mac = lower(r.fields->>'mac'), read_at = GREATEST(f.read_at, r.read_at), updated_at = NOW()
FROM devices d
JOIN device_records r ON r.device_id = d.id AND r.category = 'network' AND r.entity = 'arp' AND r.key = d.address
WHERE f.device_id = d.id
  AND r.fields->>'mac' ~ '^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$'
  AND f.mac = '';
