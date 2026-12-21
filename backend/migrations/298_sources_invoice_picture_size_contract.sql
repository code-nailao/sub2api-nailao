-- Replace only the byte-range check, in the migration runner's transaction.
-- All earlier pictures and all writes accepted by the old server remain valid.
ALTER TABLE sources_invoice_pictures
    DROP CONSTRAINT IF EXISTS sources_invoice_pictures_size_bytes_check,
    ADD CONSTRAINT sources_invoice_pictures_size_bytes_check
        CHECK (size_bytes BETWEEN 1 AND 26214400);
