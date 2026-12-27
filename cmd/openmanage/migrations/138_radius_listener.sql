-- The Wi-Fi sign-in (RADIUS) switch set in the UI. One row, absent means off. Additive: an
-- older app version ignores the table, and rolling back only loses the switch position.
CREATE TABLE IF NOT EXISTS radius_listener (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    enabled BOOLEAN NOT NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
