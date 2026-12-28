-- When the client's current association began, by the access point's own count. It tells a real
-- move from an entry left behind on the previous access point. Rolling back loses nothing else.
ALTER TABLE wifi_client_state ADD COLUMN IF NOT EXISTS assoc_started_at TIMESTAMPTZ;
