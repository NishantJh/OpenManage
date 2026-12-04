-- V9 mDNS reflector: avahi-daemon has no UCI config, so its file edit (interfaces, prior
-- values, content hash) is stored with the run for apply and undo. Additive; an old app
-- ignores the column and a rollback loses only that detail for past runs.
ALTER TABLE vlan2_runs ADD COLUMN IF NOT EXISTS avahi JSONB NOT NULL DEFAULT '{}'::jsonb;
