-- A firmware inventory updated the stored release but not the release line the device list
-- shows, so an upgraded device kept its old version. Rewrite only lines that do not name the
-- stored release. The next read of the device puts its own wording back.
UPDATE device_records SET fields = fields || jsonb_build_object('release_description',
    trim('OpenWrt ' || (fields->>'release') || ' ' || COALESCE(fields->>'revision', '')))
WHERE category = 'device' AND entity = 'device' AND key = 'device'
  AND COALESCE(fields->>'release', '') <> ''
  AND COALESCE(fields->>'release_description', '') <> ''
  AND position(fields->>'release' IN fields->>'release_description') = 0;

UPDATE devices d SET firmware = r.fields->>'release_description'
FROM device_records r
WHERE r.device_id = d.id AND r.category = 'device' AND r.entity = 'device' AND r.key = 'device'
  AND COALESCE(r.fields->>'release', '') <> ''
  AND COALESCE(r.fields->>'release_description', '') <> ''
  AND position(r.fields->>'release' IN d.firmware) = 0;
