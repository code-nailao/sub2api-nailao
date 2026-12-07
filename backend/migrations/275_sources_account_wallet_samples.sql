-- Append-only upstream wallet balance samples for rate estimation. Display data
-- only: no credentials, no charging records and no changes to existing tables.
CREATE TABLE IF NOT EXISTS sources_account_wallet_samples (
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    checked_at TIMESTAMPTZ NOT NULL,
    identity VARCHAR(64) NOT NULL,
    remaining TEXT NOT NULL,
    unit VARCHAR(16) NOT NULL DEFAULT '',
    balance_account_id BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (account_id, checked_at)
);
CREATE INDEX IF NOT EXISTS idx_sources_wallet_samples_checked
    ON sources_account_wallet_samples (checked_at);
