-- Status light (docs/dev/design/led-status.md). Opt-in per device: OpenManage drives the
-- device LEDs at run time through sysfs (no flash write) and puts the pattern back after a
-- reboot. `originals` holds each LED's trigger and brightness from before the user turned it
-- on, so turning it off restores them. Additive and restart-safe. Rollback: an old app ignores
-- the table; dropping it loses only the saved choices.
CREATE TABLE IF NOT EXISTS led_status (
    device_id UUID PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    group_key TEXT NOT NULL DEFAULT '',
    judge TEXT NOT NULL DEFAULT 'internet',
    mapping JSONB,
    originals JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_state TEXT NOT NULL DEFAULT '',
    last_applied_at TIMESTAMPTZ,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
