-- Both receipt types use the same ID space for negative invoice order IDs.
-- Keep the receipt even if the used adjustment is later removed.
CREATE TABLE IF NOT EXISTS sources_admin_deposits (
    id BIGINT PRIMARY KEY DEFAULT nextval('sources_invoice_credits_id_seq'),
    adjustment_id BIGINT NOT NULL UNIQUE CHECK (adjustment_id > 0),
    user_id BIGINT NOT NULL CHECK (user_id > 0),
    admin_id BIGINT NOT NULL CHECK (admin_id > 0),
    principal_cents BIGINT NOT NULL CHECK (principal_cents >= 0),
    bonus_cents BIGINT NOT NULL CHECK (bonus_cents >= 0),
    credit_ref UUID NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (principal_cents > 0 OR bonus_cents > 0)
);

CREATE INDEX IF NOT EXISTS sources_admin_deposits_user_created_idx
    ON sources_admin_deposits (user_id, created_at DESC, id);
