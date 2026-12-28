-- Optional read-only connection to the network's DNS server (AdGuard Home) for site names.
-- Rolling back loses the saved login; names fall back to the router's DNS log.
CREATE TABLE IF NOT EXISTS dns_server_settings (
  id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
  url TEXT NOT NULL,
  username TEXT NOT NULL DEFAULT '',
  password_ciphertext BYTEA,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
