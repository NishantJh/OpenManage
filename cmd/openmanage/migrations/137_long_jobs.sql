-- Progress of long actions (which device, which step, how long), so the web app can show it
-- during the wait and after a reload, and can tell the usual time from earlier runs.
-- Additive and restart-safe. Rolling back loses only this progress history.
CREATE TABLE IF NOT EXISTS long_jobs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  kind TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'running',
  devices JSONB NOT NULL DEFAULT '[]',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS long_jobs_one_running ON long_jobs (kind, target) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS long_jobs_latest ON long_jobs (kind, started_at DESC);
