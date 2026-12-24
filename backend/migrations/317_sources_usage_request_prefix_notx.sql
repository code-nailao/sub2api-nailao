-- Bytewise prefix bounds also work on databases with a non-C default collation.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_request_prefix
    ON usage_logs (request_id COLLATE "C", created_at);
