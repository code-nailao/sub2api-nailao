-- Ownership, immutable authorization and receipt for a single submission.
-- The held funds live in users.frozen_balance alongside existing reservations.
CREATE TABLE IF NOT EXISTS sources_model_hub_tasks (
    id VARCHAR(128) PRIMARY KEY,
    user_id BIGINT NOT NULL,
    api_key_id BIGINT NOT NULL,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    account_ref VARCHAR(128) NOT NULL,
    capability VARCHAR(32) NOT NULL,
    path VARCHAR(128) NOT NULL,
    model VARCHAR(100) NOT NULL,
    stream BOOLEAN NOT NULL,
    fingerprint VARCHAR(128) NOT NULL,
    rate NUMERIC NOT NULL CHECK (rate >= 0),
    hold NUMERIC(20,8) NOT NULL CHECK (hold >= 0),
    max_cost VARCHAR(24) NOT NULL,
    account_rate NUMERIC NOT NULL CHECK (account_rate >= 0),
    account_default BOOLEAN NOT NULL,
    account_hold NUMERIC(20,8) NOT NULL CHECK (account_hold >= 0),
    account_concurrency INTEGER NOT NULL,
    user_concurrency INTEGER NOT NULL,
    state VARCHAR(16) NOT NULL CHECK (state IN ('reserved','sending','running','review','settled','released')),
    upstream_id VARCHAR(256) NOT NULL DEFAULT '',
    poll_origin VARCHAR(512) NOT NULL DEFAULT '',
    reason VARCHAR(128) NOT NULL DEFAULT '',
    result VARCHAR(32) NOT NULL DEFAULT '',
    cost TEXT NOT NULL DEFAULT '',
    actual NUMERIC(20,8) NOT NULL DEFAULT 0 CHECK (actual >= 0 AND actual <= hold),
    usage_log_id BIGINT,
    expires_at BIGINT NOT NULL DEFAULT 0,
    outputs INTEGER NOT NULL DEFAULT 0,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK ((state = 'settled') = (usage_log_id IS NOT NULL)),
    CHECK (state = 'settled' OR actual = 0)
);

-- A receipt remains bound even after a release or key rotation.
CREATE UNIQUE INDEX IF NOT EXISTS sources_model_hub_receipt
    ON sources_model_hub_tasks (upstream_id) WHERE upstream_id <> '';
CREATE INDEX IF NOT EXISTS sources_model_hub_pending_user
    ON sources_model_hub_tasks (user_id, api_key_id) INCLUDE (hold)
    WHERE state IN ('reserved','sending','running','review');
CREATE INDEX IF NOT EXISTS sources_model_hub_pending_account
    ON sources_model_hub_tasks (account_id) INCLUDE (account_hold)
    WHERE state IN ('reserved','sending','running','review');
CREATE INDEX IF NOT EXISTS sources_model_hub_due
    ON sources_model_hub_tasks (next_at, id) WHERE state IN ('reserved','sending','running');
CREATE INDEX IF NOT EXISTS sources_model_hub_review
    ON sources_model_hub_tasks (created_at, id) WHERE state = 'review';

-- Only the action, reviewer identifier and reason digest are retained.
CREATE TABLE IF NOT EXISTS sources_model_hub_review_events (
    id BIGSERIAL PRIMARY KEY,
    task_id VARCHAR(128) NOT NULL REFERENCES sources_model_hub_tasks(id),
    audit VARCHAR(128) NOT NULL,
    state VARCHAR(16) NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS sources_model_hub_review_history
    ON sources_model_hub_review_events (task_id, id);
