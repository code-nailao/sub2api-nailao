-- Unverified and historical rows stay NULL. Only the existing typed message
-- digest belongs here, never a wire identifier or a response body.
-- A NULL decision identifies an older writer. New writers explicitly set
-- it even for a rejected message, so a losing claim cannot inherit a sample.
ALTER TABLE public.usage_logs
    ADD COLUMN message_id_digest varchar(67) COLLATE "C",
    ADD COLUMN message_digest_checked boolean;
