SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_ops_automation_policy (
    singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
    revision BIGINT NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL,
    config JSONB NOT NULL
);

CREATE TABLE IF NOT EXISTS sources_ops_automation_plans (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    actor_id BIGINT NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1,
    policy_revision BIGINT NOT NULL,
    kind TEXT NOT NULL,
    state TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    spec JSONB NOT NULL,
    confirmation TEXT UNIQUE,
    account_fence TEXT NOT NULL,
    group_ids BIGINT[] NOT NULL,
    execute_at TIMESTAMPTZ,
    restore_at TIMESTAMPTZ,
    hold_started_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE UNIQUE INDEX IF NOT EXISTS sources_ops_automation_open_account_idx
    ON sources_ops_automation_plans (account_id)
    WHERE state IN ('scheduled','pausing','paused','restoring','awaiting_probe');
CREATE INDEX IF NOT EXISTS sources_ops_automation_due_idx
    ON sources_ops_automation_plans (execute_at, id)
    WHERE state IN ('scheduled','pausing','paused','restoring','awaiting_probe');

CREATE TABLE IF NOT EXISTS sources_ops_automation_audit (
    id BIGSERIAL PRIMARY KEY,
    plan_id BIGINT,
    account_id BIGINT,
    actor_id BIGINT,
    policy_revision BIGINT NOT NULL,
    action TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    previous_concurrency INTEGER,
    new_concurrency INTEGER,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS sources_ops_automation_audit_account_idx
    ON sources_ops_automation_audit (account_id, id DESC);

-- Receipts contain only a digest of the billing operation key, never headers,
-- request bodies or upstream text. The sampled traffic has already occurred.
CREATE TABLE IF NOT EXISTS sources_ops_automation_completions (
    receipt BYTEA PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    policy_revision BIGINT NOT NULL,
    concurrency INTEGER NOT NULL,
    first_token_ms INTEGER,
    started_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS sources_ops_automation_completion_account_idx
    ON sources_ops_automation_completions (account_id, started_at DESC);
CREATE INDEX IF NOT EXISTS sources_ops_automation_completion_group_idx
    ON sources_ops_automation_completions (group_id, started_at DESC);
CREATE INDEX IF NOT EXISTS sources_ops_automation_completion_time_idx
    ON sources_ops_automation_completions (started_at);

CREATE TABLE IF NOT EXISTS sources_ops_automation_promotions (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    policy_revision BIGINT NOT NULL,
    activated_at TIMESTAMPTZ NOT NULL,
    observed_concurrency INTEGER NOT NULL
);

ALTER TABLE sources_account_probe_runs
    ADD COLUMN IF NOT EXISTS automation_account_version TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS automation_plan_revision BIGINT;
