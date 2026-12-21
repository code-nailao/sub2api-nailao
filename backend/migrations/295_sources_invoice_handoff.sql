ALTER TABLE sources_invoices
    ADD COLUMN IF NOT EXISTS finance_sent_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS finance_sent_by BIGINT NULL;
