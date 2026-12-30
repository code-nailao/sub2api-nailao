-- Operator review and the discovery it authorized are replaced together.
-- The discovery timestamp is never advanced by an edit.
CREATE TABLE IF NOT EXISTS sources_model_hub_catalog (
    group_id BIGINT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL DEFAULT 1,
    binding_digest TEXT NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL,
    paused BOOLEAN NOT NULL DEFAULT TRUE,
    models JSONB NOT NULL DEFAULT '[]'::jsonb
);
