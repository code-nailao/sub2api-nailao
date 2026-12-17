-- Existing requests retain their original offline workflow. Only new requests
-- with a configured rule carry a snapshot of the selected terms.
ALTER TABLE sources_invoices ADD COLUMN IF NOT EXISTS terms JSONB;
