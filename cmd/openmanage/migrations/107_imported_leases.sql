-- AO7 optional lease import (docs/ap-only-mode.md). One import at a time: a new import
-- replaces the previous rows. Only the keyed MAC hash and the masked hint are stored, never
-- the full MAC, and the lease file has no secrets. Additive and restart-safe: an old app
-- ignores the table; a rollback loses only the imported names.
CREATE TABLE IF NOT EXISTS imported_leases (
    id          BIGSERIAL PRIMARY KEY,
    ip          TEXT NOT NULL,
    mac_key     BYTEA NOT NULL,
    mac_hint    TEXT NOT NULL,
    hostname    TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL,
    imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    imported_by UUID
);
CREATE INDEX IF NOT EXISTS imported_leases_ip_idx ON imported_leases (ip);
