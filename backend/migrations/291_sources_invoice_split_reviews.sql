-- A reviewer that only understands whole orders must not release a shared
-- reservation when rolling back. A guarded invoice can leave pending only
-- after the split-aware reviewer removes its guard in the same transaction.
CREATE UNIQUE INDEX IF NOT EXISTS sources_invoices_id_status
    ON sources_invoices (id, status);

CREATE TABLE IF NOT EXISTS sources_invoice_split_reviews (
    invoice_id BIGINT PRIMARY KEY,
    pending_status TEXT NOT NULL DEFAULT 'pending' CHECK (pending_status = 'pending'),
    FOREIGN KEY (invoice_id, pending_status) REFERENCES sources_invoices (id, status)
);

INSERT INTO sources_invoice_split_reviews (invoice_id)
SELECT DISTINCT p.invoice_id
FROM sources_invoice_order_parts p
JOIN sources_invoices i ON i.id=p.invoice_id
WHERE i.status='pending'
ON CONFLICT DO NOTHING;
