-- C6 review: switch parents were matched by lower(name) while duplicates were allowed, so a
-- second "Hall switch" could never be chosen. Keep the oldest row's name and give each later
-- duplicate a short id suffix, then make the name unique case-insensitively. device_uplinks
-- stores only a name and has always resolved duplicates to the oldest row, so those wiring
-- entries keep their old meaning; the renamed duplicate simply stops being ambiguous.
-- Additive and restart-safe: no row is deleted and a second run changes nothing.
WITH ranked AS (
    SELECT id, name, row_number() OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS rn
    FROM network_switches
)
UPDATE network_switches s
SET name = left(r.name, 45) || ' ' || left(r.id::text, 8), updated_at = NOW()
FROM ranked r
WHERE s.id = r.id AND r.rn > 1;

CREATE UNIQUE INDEX IF NOT EXISTS network_switches_name_unique ON network_switches (lower(name));
