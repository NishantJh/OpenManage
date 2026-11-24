-- L22 status reads: one row holding whether Operators may read the system and kernel logs.
-- Logs are Admin-only by default (settings-full P4). Additive and restart-safe. An older image
-- refuses to start while the database lists this migration, so a rollback needs a database
-- restore; the choice itself falls back to Admin-only.
CREATE TABLE IF NOT EXISTS status_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id = TRUE),
    logs_for_operators BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO status_settings (id, logs_for_operators)
VALUES (TRUE, FALSE)
ON CONFLICT (id) DO NOTHING;
