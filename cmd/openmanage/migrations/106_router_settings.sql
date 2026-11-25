-- AP-only mode (docs/ap-only-mode.md, AO0/AO2). One row holds the user's answer about the
-- main router and the last read-only fingerprint. The mode itself is derived from device
-- roles and is never stored. Additive and restart-safe: an old app ignores the table; a
-- rollback loses only the answer and the fingerprint, not any device state.
CREATE TABLE IF NOT EXISTS router_settings (
    id                  BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    router_kind         TEXT NOT NULL DEFAULT 'unknown' CHECK (router_kind IN ('openwrt','other','unknown')),
    fingerprint_kind    TEXT NOT NULL DEFAULT '' CHECK (fingerprint_kind IN ('','openwrt','other','unknown')),
    fingerprint_label   TEXT NOT NULL DEFAULT '',
    fingerprint_address TEXT NOT NULL DEFAULT '',
    fingerprint_at      TIMESTAMPTZ,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO router_settings (id) VALUES (TRUE) ON CONFLICT (id) DO NOTHING;
