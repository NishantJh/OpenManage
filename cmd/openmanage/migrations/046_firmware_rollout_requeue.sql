-- Counts how often a stopped, never-flashed device job was returned to the queue
-- by a resume. Cancel stays blocked once any device job has started, even after
-- the job link is cleared.
ALTER TABLE firmware_rollout_devices
    ADD COLUMN IF NOT EXISTS requeued_count INTEGER NOT NULL DEFAULT 0 CHECK (requeued_count >= 0);
