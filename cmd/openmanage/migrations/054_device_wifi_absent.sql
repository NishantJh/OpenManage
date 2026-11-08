-- Devices without Wi-Fi radios (routers, wired-only boxes) can be acknowledged once so the
-- Wi-Fi checks stop reporting them as broken. Additive and restart-safe.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS wifi_absent BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN devices.wifi_absent IS
    'Administrator acknowledged that this device has no Wi-Fi radios; Wi-Fi checks skip it';
