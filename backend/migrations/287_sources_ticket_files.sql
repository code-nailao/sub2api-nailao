-- Contact and diagnostics are read only by the detail handler.
ALTER TABLE sources_tickets ADD COLUMN IF NOT EXISTS details JSONB;

-- Retain the original message column for older readers. Only long first
-- messages need an overflow value. Replies keep their original length limit.
ALTER TABLE sources_ticket_messages ADD COLUMN IF NOT EXISTS body_tail VARCHAR(8000);

-- Reference a successful message to make retries safe even if the HTTP
-- response was lost. User and staff endpoints have separate namespaces.
CREATE TABLE IF NOT EXISTS sources_ticket_submissions (
    author_id BIGINT NOT NULL,
    is_staff BOOLEAN NOT NULL,
    client_id UUID NOT NULL,
    fingerprint BYTEA NOT NULL,
    message_id BIGINT NOT NULL REFERENCES sources_ticket_messages(id) ON DELETE CASCADE,
    PRIMARY KEY (author_id, is_staff, client_id)
);
CREATE INDEX IF NOT EXISTS sources_ticket_submissions_message_idx
    ON sources_ticket_submissions (message_id);

-- Drafts have no message and cannot be read. Keep an object reference
-- after deletion so a later sweep can remove its private contents.
CREATE TABLE IF NOT EXISTS sources_ticket_attachments (
    id BIGSERIAL PRIMARY KEY,
    message_id BIGINT REFERENCES sources_ticket_messages(id) ON DELETE SET NULL,
    object_id UUID NOT NULL UNIQUE,
    object_prefix TEXT NOT NULL,
    media_type TEXT NOT NULL CHECK (media_type IN ('image/png','image/jpeg','image/webp','image/gif')),
    byte_size INTEGER NOT NULL CHECK (byte_size BETWEEN 1 AND 5242880),
    checksum BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS sources_ticket_attachments_message_idx
    ON sources_ticket_attachments(message_id, id);
CREATE INDEX IF NOT EXISTS sources_ticket_attachments_drafts_idx
    ON sources_ticket_attachments(created_at) WHERE message_id IS NULL;
