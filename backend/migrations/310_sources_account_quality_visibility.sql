-- Display and enrollment policy only. No account, schedule or run is changed.
SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_account_quality_visibility (
    singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
    revision BIGINT NOT NULL DEFAULT 0,
    probe_excluded_group_ids BIGINT[] NOT NULL DEFAULT '{}',
    metrics_excluded_group_ids BIGINT[] NOT NULL DEFAULT '{}'
);

INSERT INTO sources_account_quality_visibility DEFAULT VALUES ON CONFLICT DO NOTHING;
