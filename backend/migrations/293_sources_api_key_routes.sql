-- Single and unbound keys have no rows. For a smart key position 1 must
-- match api_keys.group_id. Keep the original binding authoritative.
CREATE TABLE IF NOT EXISTS sources_api_key_routes (
    api_key_id BIGINT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    position SMALLINT NOT NULL CHECK (position BETWEEN 1 AND 8),
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    PRIMARY KEY (api_key_id, position),
    UNIQUE (api_key_id, group_id)
);

CREATE INDEX IF NOT EXISTS sources_api_key_routes_group_idx
    ON sources_api_key_routes (group_id, api_key_id);
