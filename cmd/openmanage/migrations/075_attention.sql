-- Pillar 11 (plan.md Section 17, docs/guided-care.md G1): per-user dismissals for the
-- attention feed. Read-only suggestions are computed from data OpenManage already holds;
-- this table only remembers that one user asked to hide one note for a while. A missing or
-- expired row means the item is visible.
--
-- The only outbound request in the feed is the optional firmware check against the build
-- server the administrator configured (3 s timeout); no source opens an SSH session.
--
-- Additive and restart-safe: an older app ignores the table, and the feed still works with
-- every item visible. Rollback loses only dismissal choices (no device or network data).
CREATE TABLE IF NOT EXISTS attention_dismissals (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_key TEXT NOT NULL CHECK (char_length(item_key) BETWEEN 1 AND 200),
    dismissed_until TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, item_key)
);

-- Expired rows are ignored when reading; the index keeps that read cheap.
CREATE INDEX IF NOT EXISTS attention_dismissals_until_idx
    ON attention_dismissals (dismissed_until);
