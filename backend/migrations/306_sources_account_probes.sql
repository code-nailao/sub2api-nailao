-- Admin-only, synthetic model probes. No defaults enable upstream traffic.
SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_probe_banks (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1,
    questions JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE IF NOT EXISTS sources_account_probe_plans (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    bank_id BIGINT NOT NULL REFERENCES sources_probe_banks(id),
    model TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT false,
    interval_minutes INTEGER NOT NULL DEFAULT 60,
    revision BIGINT NOT NULL DEFAULT 1,
    next_run_at TIMESTAMPTZ,
    paused_reason TEXT NOT NULL DEFAULT '',
    guard_enabled BOOLEAN NOT NULL DEFAULT false,
    isolated BOOLEAN NOT NULL DEFAULT false,
    wrong_streak INTEGER NOT NULL DEFAULT 0,
    correct_streak INTEGER NOT NULL DEFAULT 0,
    streak_bank_revision BIGINT NOT NULL DEFAULT 0,
    streak_model TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS sources_account_probe_due_idx
    ON sources_account_probe_plans (next_run_at, account_id) WHERE enabled;

CREATE INDEX IF NOT EXISTS sources_account_probe_isolated_idx
    ON sources_account_probe_plans (account_id) WHERE isolated AND guard_enabled;

-- A run is committed before any outbound request. Past questions remain
-- readable after a bank is edited or removed. Its ID is also the draw number.
CREATE TABLE IF NOT EXISTS sources_account_probe_runs (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    request_key TEXT NOT NULL,
    source TEXT NOT NULL,
    status TEXT NOT NULL,
    bank_id BIGINT NOT NULL,
    bank_name TEXT NOT NULL,
    bank_version TEXT NOT NULL,
    bank_revision BIGINT NOT NULL,
    category TEXT NOT NULL,
    question JSONB NOT NULL,
    model TEXT NOT NULL,
    actual_model TEXT NOT NULL DEFAULT '',
    format TEXT NOT NULL DEFAULT '',
    output TEXT NOT NULL DEFAULT '',
    error_code TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    first_token_ms BIGINT,
    duration_ms BIGINT,
    reviewed_at TIMESTAMPTZ,
    guard_action TEXT NOT NULL DEFAULT '',
    UNIQUE (account_id, request_key)
);

CREATE INDEX IF NOT EXISTS sources_account_probe_history_idx
    ON sources_account_probe_runs (account_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS sources_account_probe_pending_idx
    ON sources_account_probe_runs (account_id)
    WHERE status = 'running' OR (status = 'unknown' AND reviewed_at IS NULL);
CREATE INDEX IF NOT EXISTS sources_account_probe_stale_idx
    ON sources_account_probe_runs (started_at) WHERE status = 'running';
