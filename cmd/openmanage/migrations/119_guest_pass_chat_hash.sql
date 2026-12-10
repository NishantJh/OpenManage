-- Store keyed hashes of guest-pass chat IDs instead of plaintext/masked chat_id (AUD-011b).
-- Additive and restart-safe: adds chat_id_hash BYTEA and an index; legacy chat_id is cleared
-- to '' by an idempotent startup backfill (the legacy column is not dropped to stay compatible
-- with additive-only migrations).
ALTER TABLE guest_pass_keys
    ADD COLUMN IF NOT EXISTS chat_id_hash BYTEA;

CREATE INDEX IF NOT EXISTS guest_pass_keys_chat_id_hash_idx
    ON guest_pass_keys (chat_id_hash)
    WHERE chat_id_hash IS NOT NULL;
