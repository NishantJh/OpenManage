-- One-click reinstall after a flash (docs/firmware-upgrades.md, "Reinstalling everything
-- that is missing"). A batch records one administrator request to install several confirmed
-- package sources on a device, one after another, stopping at the first failure. Each step
-- is an ordinary package_installs row that points back here. Additive and re-runnable; old
-- app versions ignore the table and the column. Dropping them loses only batch history.
CREATE TABLE IF NOT EXISTS package_reinstall_batches (
    id BIGSERIAL PRIMARY KEY,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    source_ids JSONB NOT NULL,
    completed INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'stopped')),
    detail TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

-- At most one batch runs on a device at a time.
CREATE UNIQUE INDEX IF NOT EXISTS package_reinstall_batches_one_running_per_device
    ON package_reinstall_batches (device_id) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS package_reinstall_batches_device_idx
    ON package_reinstall_batches (device_id, created_at DESC);

ALTER TABLE package_installs
    ADD COLUMN IF NOT EXISTS batch_id BIGINT REFERENCES package_reinstall_batches(id) ON DELETE SET NULL;
