ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS anthropic_cache_ttl_mode VARCHAR(16) NOT NULL DEFAULT 'inherit';
