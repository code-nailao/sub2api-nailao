-- The marker protects the whole customer request. Separate attempt numbers
-- prevent an old task from settling an unconfirmed later turn.
ALTER TABLE sources_personal_spends
    ADD COLUMN IF NOT EXISTS dispatch_seq bigint NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS sources_personal_dispatches (
    user_id bigint NOT NULL,
    request_id uuid NOT NULL,
    seq bigint NOT NULL,
    outcome text NOT NULL,
    status_code integer,
    billing_request_id text,
    billing_fingerprint text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (user_id,request_id,seq)
);
