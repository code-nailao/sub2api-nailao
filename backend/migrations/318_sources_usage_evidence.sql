-- Only committed billing claims have evidence. The digest links the existing
-- (api_key_id, request_id) pair without copying either identifier.
CREATE TABLE IF NOT EXISTS sources_usage_evidence (
    event_id BYTEA PRIMARY KEY,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    basis JSONB NOT NULL
);

CREATE INDEX IF NOT EXISTS sources_usage_evidence_recorded_at_brin
    ON sources_usage_evidence USING brin (recorded_at);
