-- Header edits never change a submitted application.
CREATE TABLE IF NOT EXISTS sources_invoice_headers (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('company', 'person')),
    name TEXT NOT NULL,
    tax TEXT NOT NULL,
    email TEXT NOT NULL,
    address TEXT NOT NULL,
    phone TEXT NOT NULL,
    bank TEXT NOT NULL,
    account TEXT NOT NULL,
    is_default BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_headers_default
    ON sources_invoice_headers (user_id) WHERE is_default;
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_headers_company
    ON sources_invoice_headers (user_id, tax) WHERE kind = 'company';
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_headers_person
    ON sources_invoice_headers (user_id, name, lower(email)) WHERE kind = 'person';
CREATE INDEX IF NOT EXISTS sources_invoice_headers_owner ON sources_invoice_headers (user_id, id);

CREATE TABLE IF NOT EXISTS sources_invoices (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    header JSONB NOT NULL,
    amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
    email TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    number TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    reviewed_by BIGINT,
    CHECK (
        (status = 'pending' AND number = '' AND reason = '' AND reviewed_at IS NULL AND reviewed_by IS NULL)
        OR (status = 'issued' AND number <> '' AND reason = '' AND reviewed_at IS NOT NULL AND reviewed_by IS NOT NULL)
        OR (status = 'rejected' AND number = '' AND reason <> '' AND reviewed_at IS NOT NULL AND reviewed_by IS NOT NULL)
    )
);
CREATE INDEX IF NOT EXISTS sources_invoices_owner ON sources_invoices (user_id, id DESC);
CREATE INDEX IF NOT EXISTS sources_invoices_status ON sources_invoices (status, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoices_number ON sources_invoices (number) WHERE status = 'issued';

-- Positive IDs denote payment orders, negative IDs denote manual credit records.
-- Rejection preserves the original line and releases only its active claim.
CREATE TABLE IF NOT EXISTS sources_invoice_orders (
    invoice_id BIGINT NOT NULL REFERENCES sources_invoices(id),
    order_id BIGINT NOT NULL CHECK (order_id <> 0),
    order_no TEXT NOT NULL,
    paid_cents BIGINT NOT NULL CHECK (paid_cents > 0),
    released_at TIMESTAMPTZ,
    PRIMARY KEY (invoice_id, order_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoice_orders_active
    ON sources_invoice_orders (order_id) WHERE released_at IS NULL;
