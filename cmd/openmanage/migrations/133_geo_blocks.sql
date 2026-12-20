-- Network-wide country blocking (docs/dev/design/geo-block.md). OpenManage keeps the
-- country list here; the router holds only runtime nftables rules (table inet
-- openmanage_geo) and no country sets on flash. Additive and restart-safe. Rollback: an
-- old app ignores the table; dropping it loses only the saved block list (the router
-- rules clear on reboot).
CREATE TABLE IF NOT EXISTS geo_blocks (
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    country_code TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    applied_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (device_id, country_code)
);
