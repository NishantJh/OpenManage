ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS config TEXT NOT NULL DEFAULT 'wireless';
ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS option_name TEXT NOT NULL DEFAULT '';
ALTER TABLE wifi_secret_changes ADD COLUMN IF NOT EXISTS secret_digest TEXT NOT NULL DEFAULT '';
