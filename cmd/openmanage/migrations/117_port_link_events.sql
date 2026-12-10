-- Port link changes (up, down, speed) seen between two stored reads of the same device. Feeds the
-- link-change log on Topology. Additive; rolling back drops only this history. Kept 30 days, 200 per device.
CREATE TABLE IF NOT EXISTS port_link_events (
  id BIGSERIAL PRIMARY KEY,
  device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  port TEXT NOT NULL,
  up BOOLEAN NOT NULL,
  speed_mbps INTEGER NOT NULL DEFAULT 0,
  prev_up BOOLEAN NOT NULL,
  prev_speed_mbps INTEGER NOT NULL DEFAULT 0,
  at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS port_link_events_device_at ON port_link_events (device_id, at DESC);
