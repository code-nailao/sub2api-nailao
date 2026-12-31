CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_message_digest
    ON public.usage_logs (message_id_digest) WHERE message_id_digest IS NOT NULL;
