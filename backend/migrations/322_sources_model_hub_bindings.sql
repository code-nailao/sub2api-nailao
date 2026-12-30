-- Persist the dedicated scope independently of discovery. Missing configuration
-- after a restart must never reclassify these accounts as regular gateway pools.
CREATE TABLE IF NOT EXISTS sources_model_hub_bindings (
    group_id BIGINT PRIMARY KEY REFERENCES groups(id),
    account_ids BIGINT[] NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
