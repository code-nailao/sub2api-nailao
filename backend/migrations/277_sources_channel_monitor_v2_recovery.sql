-- Stage the next unapplied minute before recomputing a recent window. A
-- failed transaction or a worker restart then leaves the same window pending.
ALTER TABLE channel_monitor_v2_watermarks
    ADD COLUMN IF NOT EXISTS recent_recompute_from TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS recent_recompute_retry_after TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_coarse BOOLEAN NOT NULL DEFAULT FALSE;
