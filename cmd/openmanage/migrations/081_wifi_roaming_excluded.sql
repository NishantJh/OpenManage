-- Wi-Fi networks the owner never wants roaming helpers for (an IoT network, say).
-- Additive and restart-safe. Nothing on any device changes when a row is added or removed.
CREATE TABLE IF NOT EXISTS wifi_roaming_excluded (
    ssid       TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID
);
