-- Read-only API tokens: remember the last client address. Additive and idempotent.
-- Rollback: old app ignores the column; nothing is lost that it needs.
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS last_used_ip TEXT;
