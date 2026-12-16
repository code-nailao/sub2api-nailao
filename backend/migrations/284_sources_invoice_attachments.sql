-- New objects are private until publication. Replacements retain the previous
-- version so restored database snapshots can still resolve the original file.
CREATE TABLE IF NOT EXISTS sources_invoice_attachments (
    id BIGSERIAL PRIMARY KEY,
    invoice_id BIGINT NOT NULL REFERENCES sources_invoices(id),
    format TEXT NOT NULL CHECK (format IN ('pdf','ofd','xml')),
    size_bytes BIGINT NOT NULL CHECK (size_bytes BETWEEN 1 AND 10485760),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    storage_prefix TEXT NOT NULL CHECK (storage_prefix <> ''),
    object_id UUID NOT NULL UNIQUE,
    uploaded_by BIGINT NOT NULL CHECK (uploaded_by > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    published_at TIMESTAMPTZ,
    replaced_at TIMESTAMPTZ,
    CHECK (replaced_at IS NULL OR published_at IS NOT NULL)
);
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_attachments_current
    ON sources_invoice_attachments(invoice_id,format)
    WHERE published_at IS NOT NULL AND replaced_at IS NULL;
CREATE INDEX IF NOT EXISTS sources_invoice_attachments_staged
    ON sources_invoice_attachments(created_at) WHERE published_at IS NULL;
