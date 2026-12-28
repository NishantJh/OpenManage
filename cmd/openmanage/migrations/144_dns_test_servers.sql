-- The user's own DNS servers for the DNS speed test. Rolling back loses only this list.
CREATE TABLE IF NOT EXISTS dns_test_servers (
  id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
  servers JSONB NOT NULL DEFAULT '[]',
  published JSONB,
  checked_at TIMESTAMPTZ,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
