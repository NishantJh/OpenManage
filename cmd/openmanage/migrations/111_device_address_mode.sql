-- AE3 (docs/handoffs/ext-ao-easy.md): a device prepared in follow mode keeps a DHCP address
-- that may move. The mode and the consecutive unreachable count live with the device; the
-- address itself stays in devices.address. Additive and restart-safe.
ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS address_mode TEXT NOT NULL DEFAULT 'static'
    CHECK (address_mode IN ('follow','static')),
  ADD COLUMN IF NOT EXISTS follow_misses INTEGER NOT NULL DEFAULT 0
    CHECK (follow_misses >= 0);
