-- Track when a passphrase change actually started applying, so an interrupted apply
-- is swept from its start time rather than from the (possibly much older) preview time.
ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS applied_at TIMESTAMPTZ;
