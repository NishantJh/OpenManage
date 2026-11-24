-- IPAM Part 0 P3 (docs/addresses.md): per-user Skip (forever) and Later (7 days) in the one
-- "Check my addresses" queue. A dismissal only hides one item for one user; it changes nothing
-- on a device and no network fact depends on it. A missing or expired row means the item is
-- visible again.
--
-- Additive and restart-safe: an older app ignores the table and shows every card. Rollback loses
-- only these personal choices.
CREATE TABLE IF NOT EXISTS ipam_queue_dismissals (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_id TEXT NOT NULL CHECK (char_length(item_id) BETWEEN 1 AND 300),
    mode TEXT NOT NULL CHECK (mode IN ('skip', 'later')),
    hidden_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, item_id),
    CHECK ((mode = 'skip' AND hidden_until IS NULL) OR (mode = 'later' AND hidden_until IS NOT NULL))
);

-- Later rows are ignored once hidden_until passes; the index keeps the read and the cleanup cheap.
CREATE INDEX IF NOT EXISTS ipam_queue_dismissals_until_idx
    ON ipam_queue_dismissals (hidden_until);
