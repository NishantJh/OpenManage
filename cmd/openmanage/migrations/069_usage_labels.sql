-- Human-readable labels for usage interfaces, collected from the wireless status on each
-- read (for example "HomeWiFi · 5 GHz" for phy0-ap0). Existing rows keep an empty label and
-- the UI falls back to a generic name until the next usage poll.
ALTER TABLE usage_counters ADD COLUMN IF NOT EXISTS label TEXT NOT NULL DEFAULT '';
