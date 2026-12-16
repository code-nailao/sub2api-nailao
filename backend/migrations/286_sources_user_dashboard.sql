-- Only completed local time buckets are published. Keep the dimension IDs so
-- platform attribution still follows the current group and account metadata.
CREATE TABLE IF NOT EXISTS sources_user_usage_hourly (
    zone TEXT NOT NULL,
    bucket_start TIMESTAMPTZ NOT NULL,
    user_id BIGINT NOT NULL,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    requests BIGINT NOT NULL,
    input_tokens BIGINT NOT NULL,
    output_tokens BIGINT NOT NULL,
    cache_creation_tokens BIGINT NOT NULL,
    cache_read_tokens BIGINT NOT NULL,
    total_cost NUMERIC NOT NULL,
    actual_cost NUMERIC NOT NULL,
    duration_sum NUMERIC NOT NULL,
    duration_count BIGINT NOT NULL,
    paid_requests BIGINT NOT NULL,
    paid_tokens BIGINT NOT NULL,
    paid_cost NUMERIC NOT NULL,
    source_signature NUMERIC NOT NULL,
    PRIMARY KEY (zone, user_id, bucket_start, group_id, account_id)
);

CREATE TABLE IF NOT EXISTS sources_user_usage_daily (
    LIKE sources_user_usage_hourly INCLUDING ALL
);

CREATE INDEX IF NOT EXISTS sources_user_usage_hourly_bucket_idx
    ON sources_user_usage_hourly (zone, bucket_start);
CREATE INDEX IF NOT EXISTS sources_user_usage_daily_bucket_idx
    ON sources_user_usage_daily (zone, bucket_start);

-- Empty time buckets have coverage but no metrics. Never infer that absence
-- of metrics means the backfill has reached that point.
CREATE TABLE IF NOT EXISTS sources_user_usage_coverage (
    zone TEXT NOT NULL,
    grain TEXT NOT NULL CHECK (grain IN ('hour', 'day')),
    bucket_start TIMESTAMPTZ NOT NULL,
    bucket_end TIMESTAMPTZ NOT NULL CHECK (bucket_end > bucket_start),
    refreshed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (zone, grain, bucket_start)
);

-- One repair cursor per local day, shared by all readers observing a mismatch.
CREATE TABLE IF NOT EXISTS sources_user_usage_dirty (
    zone TEXT NOT NULL,
    bucket_start TIMESTAMPTZ NOT NULL,
    dirty_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    next_hour TIMESTAMPTZ,
    PRIMARY KEY (zone, bucket_start)
);
CREATE INDEX IF NOT EXISTS sources_user_usage_dirty_queue_idx
    ON sources_user_usage_dirty (zone, dirty_at);

-- Indexed historical seeks resume independently of live publication.
CREATE TABLE IF NOT EXISTS sources_user_usage_backfill (
    zone TEXT PRIMARY KEY,
    search_before TIMESTAMPTZ NOT NULL,
    revision BIGINT NOT NULL DEFAULT 0,
    resume_at TIMESTAMPTZ NOT NULL DEFAULT '-infinity'
);

-- Timed-out hours are retried independently of the descending history cursor.
CREATE TABLE IF NOT EXISTS sources_user_usage_deferred (
    zone TEXT NOT NULL,
    bucket_start TIMESTAMPTZ NOT NULL,
    retry_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (zone, bucket_start)
);
CREATE INDEX IF NOT EXISTS sources_user_usage_deferred_queue_idx
    ON sources_user_usage_deferred (zone, retry_at);
