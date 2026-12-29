-- Console opt-in and delivery state only. Consumption buckets expire in Redis.
CREATE TABLE IF NOT EXISTS sources_balance_forecast (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT false,
    threshold_type TEXT NOT NULL DEFAULT 'fixed',
    threshold NUMERIC(20,8) NOT NULL DEFAULT 0,
    observed_total NUMERIC(20,8) NOT NULL DEFAULT 0,
    last_tier INTEGER NOT NULL DEFAULT 0,
    last_low TIMESTAMPTZ,
    last_eta TIMESTAMPTZ,
    notice_balance NUMERIC(20,8),
    await_debit BOOLEAN NOT NULL DEFAULT FALSE,
    visible_from TIMESTAMPTZ,
    observed_frozen NUMERIC(20,8) NOT NULL DEFAULT 0,
    observed_at TIMESTAMPTZ,
    await_since TIMESTAMPTZ,
    recheck_low_at TIMESTAMPTZ,
    active_tier INTEGER,
    eta_valid_until TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS sources_balance_alerts (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tier INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS sources_balance_alerts_owner
    ON sources_balance_alerts(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS sources_balance_alerts_expiry
    ON sources_balance_alerts(created_at);

CREATE INDEX IF NOT EXISTS sources_balance_forecast_enabled ON sources_balance_forecast(user_id) WHERE enabled;

-- A committed claim precedes each potentially billable manual health check.
CREATE TABLE IF NOT EXISTS sources_health_retests (
    ticket TEXT PRIMARY KEY,
    account_id BIGINT NOT NULL,
    operator_id BIGINT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    finished_at TIMESTAMPTZ,
    uncertain BOOLEAN NOT NULL DEFAULT TRUE,
    http_status INTEGER NOT NULL DEFAULT 0,
    timed_out BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS sources_health_retests_recent ON sources_health_retests(started_at);
CREATE INDEX IF NOT EXISTS sources_health_retests_account ON sources_health_retests(account_id,started_at DESC);
