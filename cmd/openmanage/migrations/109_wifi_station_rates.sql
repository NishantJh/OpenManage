-- QS2 (docs/guided-care.md): link rate and retry counters from `iw station dump`.
-- Additive and nullable: a device without `iw` leaves them NULL, which the score reports as
-- "no data" instead of zero. The counters are the latest sample in the hour; the score takes
-- the latest hour per client so a reassociation reset is not summed twice.
ALTER TABLE wifi_signal_hourly
  ADD COLUMN IF NOT EXISTS link_rate_mbps INTEGER CHECK (link_rate_mbps IS NULL OR link_rate_mbps BETWEEN 0 AND 100000),
  ADD COLUMN IF NOT EXISTS tx_packets BIGINT CHECK (tx_packets IS NULL OR tx_packets >= 0),
  ADD COLUMN IF NOT EXISTS tx_retries BIGINT CHECK (tx_retries IS NULL OR tx_retries >= 0),
  ADD COLUMN IF NOT EXISTS tx_failed BIGINT CHECK (tx_failed IS NULL OR tx_failed >= 0);
