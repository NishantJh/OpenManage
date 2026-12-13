-- Record whether an external switch is managed or unmanaged (default unmanaged).
-- Additive and restart-safe; OpenManage never configures switches.
ALTER TABLE network_switches
  ADD COLUMN IF NOT EXISTS managed BOOLEAN NOT NULL DEFAULT FALSE;
