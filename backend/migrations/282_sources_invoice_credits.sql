-- Offline receipts describe a completed adjustment. Keep the receipt independent
-- of the original redeem code's retention and never cascade a deletion into it.
CREATE TABLE IF NOT EXISTS sources_invoice_credits (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL CHECK (user_id > 0),
    adjustment_id BIGINT NOT NULL UNIQUE CHECK (adjustment_id > 0),
    source TEXT NOT NULL CHECK (source IN ('transfer', 'u', 'gift')),
    paid_cents BIGINT NOT NULL,
    principal_cents BIGINT NOT NULL,
    bonus_cents BIGINT NOT NULL,
    reference TEXT NOT NULL UNIQUE CHECK (reference COLLATE "C" ~ '^[A-Z0-9][A-Z0-9._-]{0,39}$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    admin_id BIGINT NOT NULL CHECK (admin_id > 0),
    CHECK (
        (source = 'gift' AND paid_cents = 0 AND principal_cents = 0 AND bonus_cents > 0)
        OR (source IN ('transfer', 'u') AND paid_cents > 0 AND principal_cents > 0
            AND bonus_cents = round(principal_cents::numeric / 100))
    )
);

-- Invoice history lists all sources. Only a transfer's paid_cents is eligible.
CREATE INDEX IF NOT EXISTS sources_invoice_credits_user_created_idx
    ON sources_invoice_credits (user_id, created_at DESC, id);
