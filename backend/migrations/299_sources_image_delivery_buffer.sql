-- Temporary encrypted bytes only. No dependency on task or billing tables.
CREATE TABLE IF NOT EXISTS sources_image_delivery_buffer (
    task_id TEXT NOT NULL CHECK (task_id ~ '^[A-Za-z0-9_-]{1,128}$'),
    image_index INTEGER NOT NULL CHECK (image_index >= 0),
    user_id BIGINT NOT NULL CHECK (user_id > 0),
    api_key_id BIGINT NOT NULL CHECK (api_key_id > 0),
    stored_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    expires_at TIMESTAMPTZ NOT NULL,
    ciphertext TEXT NOT NULL CHECK (octet_length(ciphertext) BETWEEN 1 AND 96 * 1024 * 1024),
    PRIMARY KEY (task_id, image_index),
    CHECK (expires_at > stored_at AND expires_at <= stored_at + INTERVAL '6 hours')
);

CREATE INDEX IF NOT EXISTS sources_image_delivery_buffer_expiry_idx
    ON sources_image_delivery_buffer (expires_at, task_id, image_index);
