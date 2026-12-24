-- An empty selection on older rows means the existing single bank_id.
-- Keep history's bank_id as the bank actually drawn, not the first choice.
SET LOCAL lock_timeout = '3s';

ALTER TABLE sources_account_probe_plans
    ADD COLUMN IF NOT EXISTS bank_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS isolated_at TIMESTAMPTZ;

ALTER TABLE sources_account_probe_runs
    ADD COLUMN IF NOT EXISTS bank_ids BIGINT[] NOT NULL DEFAULT '{}';
