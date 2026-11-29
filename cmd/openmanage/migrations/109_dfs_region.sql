-- India DFS (docs/dfs-india.md IN1): the radar region `iw reg get` reports for each radio.
-- Additive and re-runnable. The columns are volatile state written by the auto channel cycle;
-- an older app leaves them at their defaults and ignores them. Dropping them loses only the
-- last read region, which the next cycle writes again.
ALTER TABLE wifi_channel_state ADD COLUMN IF NOT EXISTS dfs_region TEXT NOT NULL DEFAULT '';
ALTER TABLE wifi_channel_state ADD COLUMN IF NOT EXISTS country TEXT NOT NULL DEFAULT '';
