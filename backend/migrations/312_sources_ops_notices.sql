-- Account operations notices use existing read-only wallet and quota data.
CREATE TABLE IF NOT EXISTS sources_ops_notice_config (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    revision BIGINT NOT NULL DEFAULT 1,
    enabled_at TIMESTAMPTZ
);

INSERT INTO sources_ops_notice_config(id) VALUES (1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS sources_ops_notice_channels (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(80) NOT NULL,
    kind VARCHAR(16) NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    destination_cipher TEXT NOT NULL DEFAULT '',
    secret_cipher TEXT NOT NULL DEFAULT '',
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sources_ops_notice_rules (
    id BIGSERIAL PRIMARY KEY,
    scope VARCHAR(8) NOT NULL,
    target_id BIGINT NOT NULL,
    metric VARCHAR(12) NOT NULL,
    threshold TEXT NOT NULL,
    unit VARCHAR(16) NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    notify_recovery BOOLEAN NOT NULL DEFAULT FALSE,
    notify_failure BOOLEAN NOT NULL DEFAULT FALSE,
    cooldown_minutes INT NOT NULL,
    channel_ids BIGINT[] NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (scope, target_id, metric, unit)
);

CREATE TABLE IF NOT EXISTS sources_ops_notice_episodes (
    subject_key TEXT NOT NULL,
    metric VARCHAR(12) NOT NULL,
    unit VARCHAR(16) NOT NULL,
    channel_id BIGINT NOT NULL REFERENCES sources_ops_notice_channels(id) ON DELETE CASCADE,
    fingerprint TEXT NOT NULL,
    enabled_at TIMESTAMPTZ NOT NULL,
    sample_at TIMESTAMPTZ,
    failure_at TIMESTAMPTZ,
    failure_notified_at TIMESTAMPTZ,
    episode UUID,
    active BOOLEAN NOT NULL DEFAULT FALSE,
    healthy SMALLINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (subject_key, metric, unit, channel_id)
);

CREATE TABLE IF NOT EXISTS sources_ops_notice_records (
    id BIGSERIAL PRIMARY KEY,
    event VARCHAR(24) NOT NULL,
    status VARCHAR(12) NOT NULL,
    actor_id BIGINT,
    channel_id BIGINT,
    channel_revision BIGINT,
    rule_id BIGINT,
    rule_revision BIGINT,
    scope VARCHAR(8),
    target_id BIGINT,
    subject_key TEXT,
    account_ids BIGINT[] NOT NULL DEFAULT '{}',
    metric VARCHAR(12),
    unit VARCHAR(16),
    observed_value TEXT,
    observed_at TIMESTAMPTZ,
    episode UUID,
    primary_email_cipher TEXT,
    request_id UUID,
    result_code VARCHAR(40),
    attempts INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_sources_ops_notice_test_request
    ON sources_ops_notice_records (request_id) WHERE request_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_sources_ops_notice_due
    ON sources_ops_notice_records (next_attempt_at, id) WHERE status IN ('pending', 'retry');
CREATE INDEX IF NOT EXISTS idx_sources_ops_notice_inflight
    ON sources_ops_notice_records (lease_until) WHERE status = 'sending';
CREATE INDEX IF NOT EXISTS idx_sources_ops_notice_records_created
    ON sources_ops_notice_records (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_sources_ops_notice_records_channel
    ON sources_ops_notice_records (channel_id, id DESC) WHERE channel_id IS NOT NULL;
