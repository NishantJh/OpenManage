-- NULL probed_at: the installed flags were never read from the device, so they are unknown.
-- Older failed runs stored FALSE flags without an answer. Additive and restart-safe.
ALTER TABLE wifi_usteer_setup ADD COLUMN IF NOT EXISTS probed_at TIMESTAMPTZ;

UPDATE wifi_usteer_setup SET probed_at = checked_at WHERE probed_at IS NULL AND status IN ('ok', 'partial');
