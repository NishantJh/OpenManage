-- Device-data S11 (docs/device-data.md section 8.2 rule 4): "keep it" answers to tidy-up cards.
-- One row per thing the user chose to keep although it points at something that is gone.
-- Additive; rolling back loses only these answers, so the card is shown once more.
CREATE TABLE IF NOT EXISTS tidy_keeps (
  kind        TEXT NOT NULL,
  key         TEXT NOT NULL,
  answered_by UUID,
  answered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (kind, key)
);
