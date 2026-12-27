-- The network name a tracked client used, so roaming findings can leave out networks the owner
-- marked "Never add roaming". Additive and restart-safe. Older rows stay NULL and fall back to
-- the network the client is on now. Rolling back loses only these names.
ALTER TABLE wifi_client_state ADD COLUMN IF NOT EXISTS ssid TEXT;
ALTER TABLE wifi_client_events ADD COLUMN IF NOT EXISTS ssid TEXT;
ALTER TABLE wifi_signal_hourly ADD COLUMN IF NOT EXISTS ssid TEXT;
