-- Inbound guest Wi-Fi bot (E3d, docs/guest-wifi-e3-design.md section 4). Additive and
-- re-runnable: two new columns on chat_destinations, two new tables, no data change.
--
-- accept_commands is the per-destination opt-in. It is off by default and only meaningful
-- for Telegram (Discord webhooks and push destinations cannot receive commands).
-- bot_key_text is a second, separate opt-in: temporary keys may be sent as text as well as
-- in the QR. The standing guest passphrase is never sent as text by the bot.
--
-- bot_chat_roles is the allowlist. Only a listed chat ID gets any reply at all. The chat ID
-- is sealed (AES-256-GCM, AAD bound to the row id) because chat IDs are secrets; it is
-- shown masked in the UI and never logged.
--
-- guest_bot_settings is the single-row kill switch. killed=false means the bot service is
-- allowed to run; a destination still needs its own accept_commands opt-in. Rolling back
-- leaves the tables unused; deleting them loses only the bot configuration, not the
-- guest networks or the keys already written to devices.
ALTER TABLE chat_destinations
    ADD COLUMN IF NOT EXISTS accept_commands BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS bot_key_text BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS bot_chat_roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    destination_id UUID NOT NULL REFERENCES chat_destinations(id) ON DELETE CASCADE,
    chat_id_ciphertext BYTEA NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('qr_only', 'qr_and_create')),
    label TEXT NOT NULL CHECK (char_length(label) BETWEEN 1 AND 60),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS bot_chat_roles_destination_idx ON bot_chat_roles (destination_id);

COMMENT ON COLUMN bot_chat_roles.chat_id_ciphertext IS
    'AES-256-GCM sealed Telegram chat ID; AAD binds the row id. Never logged or audited.';

CREATE TABLE IF NOT EXISTS guest_bot_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    killed BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO guest_bot_settings (id) VALUES (TRUE) ON CONFLICT DO NOTHING;

COMMENT ON TABLE guest_bot_settings IS
    'E3d kill switch: killed=true stops every bot poller and expires bot-created guest keys';
