-- Stage the next unapplied minute before recomputing a recent window. A
-- failed transaction or a worker restart then leaves the same window pending.
-- The independent coverage fields are untouched by releases that only know
-- data_through and last_successful_at, including during a rollback.
ALTER TABLE channel_monitor_v2_watermarks
    ADD COLUMN IF NOT EXISTS recent_recompute_from TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS recent_recompute_retry_after TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_coarse BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS recent_recompute_covered_through TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_succeeded_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_recompute_retention_blocked BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS recent_unobserved_from TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS recent_unobserved_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS ops_error_source_expired_before TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS manual_recompute_from TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS manual_recompute_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS manual_recompute_failed BOOLEAN NOT NULL DEFAULT FALSE;
