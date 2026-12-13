-- Opt-in per-device daily top sites visited (B4).
-- Privacy: off by default, per-device exclude list, eTLD+1 domain only, HMAC client_key only
-- (no plaintext MAC), top 20 sites/device/day, 14-day retention, hard cap 5,000 rows total.

ALTER TABLE monitoring_settings
  ADD COLUMN IF NOT EXISTS site_history_enabled BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS usage_site_excluded (
  client_key BYTEA PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS usage_site_daily (
  client_key BYTEA NOT NULL,
  day        DATE  NOT NULL,
  site       TEXT  NOT NULL,
  up_bytes   BIGINT NOT NULL DEFAULT 0,
  down_bytes BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (client_key, day, site)
);

CREATE INDEX IF NOT EXISTS usage_site_daily_day_idx ON usage_site_daily (day);
CREATE INDEX IF NOT EXISTS usage_site_daily_client_day_idx ON usage_site_daily (client_key, day DESC);
