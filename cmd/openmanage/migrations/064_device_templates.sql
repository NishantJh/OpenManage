-- New device from template (pillar 7, T). One row per apply, with the selected plan.
-- The plan holds labels, before/after values and per-item results; never a passphrase or
-- any other secret. backup_id points at the pinned pre-apply encrypted backup, which is
-- the documented undo path (there is no one-click undo).
CREATE TABLE IF NOT EXISTS template_runs (
    id BIGSERIAL PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    target_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('applying','applied','partial','failed')),
    plan JSONB NOT NULL DEFAULT '{}',
    detail TEXT NOT NULL DEFAULT '',
    backup_id UUID REFERENCES device_backups(id) ON DELETE SET NULL,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS template_runs_target_idx ON template_runs (target_id, created_at DESC, id DESC);
