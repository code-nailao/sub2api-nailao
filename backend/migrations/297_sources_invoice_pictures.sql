-- Supplements are not originals: they never participate in delivery status,
-- attachment revisions or invoice-ready notifications.
CREATE TABLE IF NOT EXISTS sources_invoice_pictures (
    id BIGSERIAL PRIMARY KEY,
    invoice_id BIGINT NOT NULL REFERENCES sources_invoices(id),
    slot SMALLINT NOT NULL CHECK (slot BETWEEN 1 AND 3),
    format TEXT NOT NULL CHECK (format IN ('jpg','png')),
    size_bytes BIGINT NOT NULL CHECK (size_bytes BETWEEN 1 AND 5242880),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    storage_prefix TEXT NOT NULL CHECK (storage_prefix <> ''),
    object_id UUID NOT NULL UNIQUE,
    uploaded_by BIGINT NOT NULL CHECK (uploaded_by > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    published_at TIMESTAMPTZ,
    replaced_at TIMESTAMPTZ,
    -- Publication round (NULL for the initial delivery) and withdrawal round.
    rework_id BIGINT REFERENCES sources_invoice_reworks(id),
    archived_rework_id BIGINT REFERENCES sources_invoice_reworks(id),
    CHECK (replaced_at IS NULL OR published_at IS NOT NULL),
    CHECK (archived_rework_id IS NULL OR replaced_at IS NOT NULL)
);
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_pictures_current
    ON sources_invoice_pictures (invoice_id, slot)
    WHERE published_at IS NOT NULL AND replaced_at IS NULL;
CREATE INDEX IF NOT EXISTS sources_invoice_pictures_staged
    ON sources_invoice_pictures (created_at) WHERE published_at IS NULL;
CREATE INDEX IF NOT EXISTS sources_invoice_pictures_history
    ON sources_invoice_pictures (archived_rework_id, id) WHERE archived_rework_id IS NOT NULL;
