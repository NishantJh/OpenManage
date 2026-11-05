-- Best-practice checks, per-device dismiss (plan.md pillar 7, C1b). Additive and re-runnable:
-- one new table. A row hides one finding code on one device from the checks list; it never
-- changes a device. Rolling back to the older app leaves the table unused (dismissed findings
-- reappear); dropping it loses only the dismissals.
CREATE TABLE IF NOT EXISTS best_practice_dismissals (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    code TEXT NOT NULL CHECK (code <> '' AND char_length(code) <= 80),
    dismissed_by UUID REFERENCES users(id) ON DELETE SET NULL,
    dismissed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (device_id, code)
);
