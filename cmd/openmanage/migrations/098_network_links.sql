-- Connections store (C1, docs/connections.md section 2): one row per node uplink, plus the
-- evidence each poll saw. Additive and restart-safe. device_uplinks stays readable and written
-- for one release; the wiring PUT writes both.
-- child_id and parent_id are TEXT because clients are keyed by hash, not UUID; the delete
-- triggers below clear device and switch links, so nothing points at a gone node.
CREATE TABLE IF NOT EXISTS network_links (
    child_kind TEXT NOT NULL CHECK (child_kind IN ('device','switch','client')),
    child_id TEXT NOT NULL CHECK (child_id <> ''),
    child_port TEXT NOT NULL DEFAULT '',
    parent_kind TEXT NOT NULL CHECK (parent_kind IN ('device','switch','internet')),
    parent_id TEXT NOT NULL DEFAULT '',
    parent_port TEXT NOT NULL DEFAULT '',
    medium TEXT NOT NULL DEFAULT 'cable' CHECK (medium IN ('cable','wifi_backhaul','wifi')),
    state TEXT NOT NULL CHECK (state IN ('confirmed','inferred','conflict','unknown')),
    confidence INT NOT NULL DEFAULT 0 CHECK (confidence BETWEEN 0 AND 100),
    source TEXT NOT NULL DEFAULT '',
    first_seen TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    PRIMARY KEY (child_kind, child_id)
);
CREATE INDEX IF NOT EXISTS network_links_parent_idx ON network_links (parent_kind, parent_id);

-- What each poll saw. Kept 7 days (pruned with the other history). Feeds confidence and "it moved".
CREATE TABLE IF NOT EXISTS network_link_evidence (
    id BIGSERIAL PRIMARY KEY,
    child_kind TEXT NOT NULL CHECK (child_kind IN ('device','switch','client')),
    child_id TEXT NOT NULL CHECK (child_id <> ''),
    child_port TEXT NOT NULL DEFAULT '',
    parent_kind TEXT NOT NULL CHECK (parent_kind IN ('device','switch','internet')),
    parent_id TEXT NOT NULL DEFAULT '',
    parent_port TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS network_link_evidence_child_idx ON network_link_evidence (child_kind, child_id, observed_at DESC);
CREATE INDEX IF NOT EXISTS network_link_evidence_time_idx ON network_link_evidence (observed_at);

-- Delete cleanup for the polymorphic ids (no foreign key possible).
CREATE OR REPLACE FUNCTION network_links_forget() RETURNS trigger AS $$
DECLARE kind TEXT := CASE TG_TABLE_NAME WHEN 'devices' THEN 'device' ELSE 'switch' END;
BEGIN
    DELETE FROM network_links WHERE (child_kind = kind AND child_id = OLD.id::text) OR (parent_kind = kind AND parent_id = OLD.id::text);
    DELETE FROM network_link_evidence WHERE (child_kind = kind AND child_id = OLD.id::text) OR (parent_kind = kind AND parent_id = OLD.id::text);
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS devices_forget_links ON devices;
CREATE TRIGGER devices_forget_links AFTER DELETE ON devices FOR EACH ROW EXECUTE FUNCTION network_links_forget();
DROP TRIGGER IF EXISTS network_switches_forget_links ON network_switches;
CREATE TRIGGER network_switches_forget_links AFTER DELETE ON network_switches FOR EACH ROW EXECUTE FUNCTION network_links_forget();

-- Backfill 1: a wiring entry naming a switch that is not in the inventory gets a switch row,
-- so the link has a real parent (the graph used to draw a phantom one).
INSERT INTO network_switches (name)
SELECT DISTINCT ON (lower(u.name)) u.name FROM device_uplinks u
WHERE u.kind = 'switch' AND u.name <> ''
  AND NOT EXISTS (SELECT 1 FROM network_switches s WHERE lower(s.name) = lower(u.name))
ORDER BY lower(u.name), u.name;

-- Backfill 2: router uplinks. The parent is the oldest router device; the router itself has none.
INSERT INTO network_links (child_kind, child_id, child_port, parent_kind, parent_id, parent_port, medium, state, confidence, source, updated_by)
SELECT 'device', d.id::text, u.local_port, 'device', r.id::text, u.port, 'cable', 'confirmed', 100, 'wiring', u.updated_by
FROM device_uplinks u
JOIN devices d ON d.id = u.device_id AND d.role <> 'router'
JOIN LATERAL (SELECT id FROM devices WHERE role = 'router' ORDER BY created_at, id LIMIT 1) r ON TRUE
WHERE u.kind = 'router'
ON CONFLICT (child_kind, child_id) DO NOTHING;

-- Backfill 3: switch uplinks, matched by lower-cased name (oldest switch wins a duplicate name).
INSERT INTO network_links (child_kind, child_id, child_port, parent_kind, parent_id, parent_port, medium, state, confidence, source, updated_by)
SELECT 'device', d.id::text, u.local_port, 'switch', s.id::text, u.port, 'cable', 'confirmed', 100, 'wiring', u.updated_by
FROM device_uplinks u
JOIN devices d ON d.id = u.device_id AND d.role <> 'router'
JOIN LATERAL (SELECT id FROM network_switches WHERE lower(name) = lower(u.name) ORDER BY created_at, id LIMIT 1) s ON TRUE
WHERE u.kind = 'switch' AND u.name <> ''
ON CONFLICT (child_kind, child_id) DO NOTHING;
