-- Device-data S10 (docs/device-data.md section 8.2 rule 2): "keep mine" answers to claim checks.
-- One row per device and kind. The signature says what the devices showed when the user chose to
-- keep their own claim; the question is asked again only if that changes. Additive; rolling back
-- loses only these answers, so a kept claim is asked about once more.
CREATE TABLE IF NOT EXISTS claim_answers (
  device_id   UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL,
  signature   TEXT NOT NULL,
  answered_by UUID,
  answered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (device_id, kind)
);
