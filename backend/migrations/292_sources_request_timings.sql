-- Short-lived observations only. Billing remains in usage_logs. No request
-- content, arbitrary metadata, header maps, balances or error text.
CREATE TABLE IF NOT EXISTS sources_request_timings (
    -- Reuse a bounded ring even when expiration is offline or multiple
    -- serving generations overlap. Keep the full identity for detail links.
    id BIGSERIAL CHECK (id > 0),
    slot INTEGER GENERATED ALWAYS AS ((id % 50000)::int) STORED PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    started_at TIMESTAMPTZ,
    api_key_id BIGINT NOT NULL,
    account_id BIGINT,
    request_id VARCHAR(128),
    client_request_id VARCHAR(128),
    usage_request_id VARCHAR(128),
    upstream_request_id VARCHAR(128),
    stream BOOLEAN NOT NULL,
    status_code SMALLINT,
    outcome VARCHAR(16) NOT NULL,
    zero_output BOOLEAN,
    read_body_ms INTEGER,
    auth_ms INTEGER,
    routing_ms INTEGER,
    connect_ms INTEGER,
    first_byte_ms INTEGER,
    upstream_ms INTEGER,
    first_token_ms INTEGER,
    first_visible_ms INTEGER,
    forward_ms INTEGER,
    response_ms INTEGER,
    total_ms INTEGER,
    attempt_count INTEGER NOT NULL,
    attempts JSONB NOT NULL DEFAULT '[]'::jsonb,
    CHECK (jsonb_typeof(attempts) = 'array' AND jsonb_array_length(attempts) <= 8)
);

CREATE INDEX IF NOT EXISTS sources_timings_time_idx
    ON sources_request_timings (created_at DESC, id DESC);
-- One shared exact-match index for all correlation namespaces.
CREATE INDEX IF NOT EXISTS sources_timings_ids_idx ON sources_request_timings
    USING gin ((ARRAY[request_id, client_request_id, usage_request_id, upstream_request_id]::text[]));
