-- Each row records what was withdrawn when a new round started.
CREATE TABLE IF NOT EXISTS sources_invoice_reworks (
    id BIGSERIAL PRIMARY KEY,
    invoice_id BIGINT NOT NULL REFERENCES sources_invoices(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    created_by BIGINT NOT NULL,
    reason TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 160),
    previous_number TEXT NOT NULL CHECK (previous_number <> ''),
    previous_reviewed_at TIMESTAMPTZ NOT NULL,
    previous_reviewed_by BIGINT NOT NULL,
    previous_finance_sent_at TIMESTAMPTZ,
    previous_finance_sent_by BIGINT
);
CREATE INDEX IF NOT EXISTS sources_invoice_reworks_history
    ON sources_invoice_reworks (invoice_id, id DESC);
CREATE INDEX IF NOT EXISTS sources_invoice_reworks_number
    ON sources_invoice_reworks (previous_number, invoice_id);

-- An issued invoice keeps its last registered number and the original
-- reservation until a new number is registered. Its round survives delivery.
ALTER TABLE sources_invoices
    ADD COLUMN IF NOT EXISTS rework_id BIGINT REFERENCES sources_invoice_reworks(id),
    ADD COLUMN IF NOT EXISTS rework_needs_number BOOLEAN NOT NULL DEFAULT FALSE;

-- Ordinary replacements and abandoned drafts are never history downloads.
ALTER TABLE sources_invoice_attachments
    ADD COLUMN IF NOT EXISTS archived_rework_id BIGINT REFERENCES sources_invoice_reworks(id);
CREATE INDEX IF NOT EXISTS sources_invoice_attachments_history
    ON sources_invoice_attachments (archived_rework_id) WHERE archived_rework_id IS NOT NULL;
