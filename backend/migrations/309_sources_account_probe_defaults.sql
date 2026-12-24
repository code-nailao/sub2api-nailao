-- A template for an explicit future choice, never a schedule or an opt-in.
SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_account_probe_defaults (
    singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
    revision BIGINT NOT NULL DEFAULT 1,
    model TEXT NOT NULL,
    bank_ids BIGINT[] NOT NULL,
    interval_minutes INTEGER NOT NULL DEFAULT 3,
    guard_enabled BOOLEAN NOT NULL DEFAULT false
);
