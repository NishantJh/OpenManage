-- Ledger of what the user entered, so pages can say "You set this, 3 Nov" (docs/device-data.md S9).
-- One row per kind + key. Values stay in their own tables; this holds who and when.
CREATE TABLE IF NOT EXISTS user_facts (
  kind       TEXT NOT NULL,
  key        TEXT NOT NULL,
  updated_by UUID,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (kind, key)
);
