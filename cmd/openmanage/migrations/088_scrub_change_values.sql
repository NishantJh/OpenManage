-- Store review R8: change rows written before the secret test was widened may hold a SIM PIN, an
-- SNMP community, a DDNS token, a URL password, or any value of a package with no typed
-- category. Blank those values once. The typed records themselves are rebuilt at startup
-- (recordsVersion). Not reversible; the encrypted snapshots still hold the full history.
UPDATE device_changes
SET old_value = '', new_value = '', summary = 'Setting ' || field || ' changed (value not shown)'
WHERE kind = 'changed' AND field <> '' AND field NOT LIKE '%\_digest' AND (
    category = 'other'
    OR lower(field) IN ('pincode', 'pin', 'community', 'param_opt', 'param_enc')
    OR lower(field) LIKE '%\_pin'
    OR old_value ~ '://[^/[:space:]@]*:[^/[:space:]@]*(@|\.\.\.$)'
    OR new_value ~ '://[^/[:space:]@]*:[^/[:space:]@]*(@|\.\.\.$)'
);
