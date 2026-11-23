-- G2: the manual auto channel check is a dry run that may take minutes (it scans every radio),
-- so it runs in the background and the page polls it. A run stores only the report; nothing
-- here changes a device, and the row survives a page reload.
CREATE TABLE IF NOT EXISTS wifi_auto_channel_runs (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    status TEXT NOT NULL CHECK (status IN ('running','done','failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 2000),
    result JSONB
);

CREATE INDEX IF NOT EXISTS wifi_auto_channel_runs_created
    ON wifi_auto_channel_runs (created_at DESC, id DESC);
