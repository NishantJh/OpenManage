-- Set when Telegram answers 401 to a bot's getUpdates: the token is revoked or wrong. The
-- poller stops, the app shows a red status and a bell item, and saving a new token clears it.
ALTER TABLE chat_destinations ADD COLUMN IF NOT EXISTS token_rejected_at TIMESTAMPTZ;
