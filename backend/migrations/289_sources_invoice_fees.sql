-- One confirmation can only claim a request once, even after its orders are
-- released. Historical invoices have no fee and require no backfill.
ALTER TABLE sources_invoices
    ADD COLUMN IF NOT EXISTS request_id UUID,
    ADD COLUMN IF NOT EXISTS fee_cents BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS fee_debit_id BIGINT,
    ADD COLUMN IF NOT EXISTS fee_refund_id BIGINT;
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_request_once
    ON sources_invoices (user_id, request_id) WHERE request_id IS NOT NULL;
