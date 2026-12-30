-- Scheduling only. The event digest matches sources_usage_evidence. No
-- references to the locked journal row: a lock timeout must be recordable.
CREATE TABLE IF NOT EXISTS sources_deepseek_usage_review (
    event_id BYTEA PRIMARY KEY,
    revision INTEGER NOT NULL,
    reason TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 1,
    failed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    retry_at TIMESTAMPTZ,
    recheck_requested BOOLEAN NOT NULL DEFAULT FALSE
);

-- A NULL retry_at holds the same checkpoint for explicit review. Only a
-- separately authorized operator may request another normal validation.
REVOKE ALL ON sources_deepseek_usage_review FROM PUBLIC;
