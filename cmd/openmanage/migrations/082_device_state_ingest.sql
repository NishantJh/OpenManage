-- Device-data store S1 (docs/device-data.md): where and when each config read came from, typed
-- records parsed from it, a plain change list, and a counter pages can watch.
-- Additive and restart-safe. An old app ignores the new columns and tables; rolling back loses
-- only the typed records and change list, which the next read rebuilds.
ALTER TABLE config_snapshots ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'poll';
ALTER TABLE config_snapshots ADD COLUMN IF NOT EXISTS read_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE config_snapshots SET read_at = last_verified_at WHERE read_at <> last_verified_at;

-- One row per typed fact on a device: category / entity / key, with its fields. Secret values are
-- stored only as keyed digests (field names end in _digest).
CREATE TABLE IF NOT EXISTS device_records (
    device_id  UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    category   TEXT NOT NULL,
    entity     TEXT NOT NULL,
    key        TEXT NOT NULL,
    fields     JSONB NOT NULL DEFAULT '{}',
    source     TEXT NOT NULL,
    read_at    TIMESTAMPTZ NOT NULL,
    first_seen TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, category, entity, key)
);

-- What changed, in plain words (never a secret). Kept 90 days.
CREATE TABLE IF NOT EXISTS device_changes (
    id          BIGSERIAL PRIMARY KEY,
    device_id   UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    snapshot_id BIGINT REFERENCES config_snapshots(id) ON DELETE SET NULL,
    category    TEXT NOT NULL,
    entity      TEXT NOT NULL,
    key         TEXT NOT NULL,
    field       TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL CHECK (kind IN ('added', 'removed', 'changed')),
    summary     TEXT NOT NULL,
    old_value   TEXT NOT NULL DEFAULT '',
    new_value   TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL,
    own_change  BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS device_changes_device_idx ON device_changes (device_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS device_changes_created_idx ON device_changes (created_at);

-- One counter that moves whenever stored device state changes.
CREATE TABLE IF NOT EXISTS device_state_meta (
    id            SMALLINT PRIMARY KEY CHECK (id = 1),
    state_version BIGINT NOT NULL DEFAULT 0
);
INSERT INTO device_state_meta(id, state_version) VALUES (1, 0) ON CONFLICT DO NOTHING;
