-- Chat destinations (Telegram bot + chat, or Discord webhook) that an administrator
-- may send a guest Wi-Fi QR to. The credentials are one AES-256-GCM sealed JSON blob;
-- the plaintext never reaches a column. Additive and restart-safe: older app versions
-- never read this table.
CREATE TABLE IF NOT EXISTS chat_destinations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind TEXT NOT NULL CHECK (kind IN ('telegram', 'discord')),
    label TEXT NOT NULL CHECK (char_length(label) BETWEEN 1 AND 60),
    secret_ciphertext BYTEA NOT NULL,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    disabled BOOLEAN NOT NULL DEFAULT FALSE
);

COMMENT ON COLUMN chat_destinations.secret_ciphertext IS
    'AES-256-GCM sealed JSON (telegram: bot_token, chat_id; discord: webhook_url); AAD binds the row id';
