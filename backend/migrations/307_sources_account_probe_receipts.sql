-- Keep only compact manual operation identifiers once the visible question
-- snapshots expire. A schedule already has a durable revision and next slot.
SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_account_probe_receipts (
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    request_key TEXT NOT NULL,
    PRIMARY KEY (account_id, request_key)
);
