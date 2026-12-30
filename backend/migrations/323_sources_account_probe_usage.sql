-- Diagnostic token counters only. Rotating question snapshots must not
-- destroy the independent evidence needed for later usage reconciliation.
SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_account_probe_usage (
    run_id BIGINT PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    model TEXT NOT NULL,
    format TEXT NOT NULL,
    input_tokens BIGINT NOT NULL CHECK (input_tokens >= 0),
    output_tokens BIGINT NOT NULL CHECK (output_tokens >= 0),
    total_tokens BIGINT NOT NULL CHECK (total_tokens = input_tokens + output_tokens),
    cache_read_tokens BIGINT CHECK (cache_read_tokens BETWEEN 0 AND input_tokens),
    cache_write_tokens BIGINT CHECK (cache_write_tokens BETWEEN 0 AND input_tokens),
    upstream_request_digest BYTEA CHECK (octet_length(upstream_request_digest) = 32),
    CHECK (coalesce(cache_read_tokens,0) + coalesce(cache_write_tokens,0) <= input_tokens)
);

CREATE INDEX IF NOT EXISTS idx_sources_account_probe_usage_at
    ON sources_account_probe_usage (account_id, recorded_at);
