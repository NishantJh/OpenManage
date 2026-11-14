-- Pillar 11 S2a (docs/updateplan-build.md): one server-side Wi-Fi optimize preview.
-- A run records the items a "Make my Wi-Fi better" preview would change, so apply can run in
-- the background without the browser. Nothing here changes a device.
--
-- skipped/notes/notice are view data that must survive a page reload; the plan's core schema
-- did not have a place for them. They never contain secrets.
CREATE TABLE IF NOT EXISTS wifi_optimize_runs (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    status TEXT NOT NULL CHECK (status IN ('previewing','previewed','applying','applied','partially_applied','failed','undoing','undone','expired')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 4000),
    skipped JSONB NOT NULL DEFAULT '[]',
    notes JSONB NOT NULL DEFAULT '[]'
);
-- At most one apply or undo may run at a time across the whole installation.
CREATE UNIQUE INDEX IF NOT EXISTS wifi_optimize_runs_one_live
    ON wifi_optimize_runs ((true)) WHERE status IN ('applying','undoing');

CREATE TABLE IF NOT EXISTS wifi_optimize_items (
    id BIGSERIAL PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES wifi_optimize_runs(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('roaming','channel','power')),
    device_id UUID REFERENCES devices(id) ON DELETE CASCADE,  -- NULL for roaming (per SSID)
    ssid TEXT,                                                 -- roaming only
    roaming_run_id BIGINT,                                     -- existing roaming run
    changes JSONB NOT NULL DEFAULT '[]',                       -- display changes, no secrets
    notice TEXT NOT NULL DEFAULT '' CHECK (char_length(notice) <= 1024),
    batch_id BIGINT,                                           -- config_changes id once previewed
    status TEXT NOT NULL CHECK (status IN ('planned','applying','applied','failed','skipped','undone')),
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 1024),
    UNIQUE (run_id, position)
);
