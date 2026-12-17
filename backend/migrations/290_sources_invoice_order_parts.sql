-- An order keeps its original exclusive reservation for the entire time
-- any part is pending or issued. This also protects existing refund paths.
-- Reservations without parts are legacy or whole-order invoices.
CREATE TABLE IF NOT EXISTS sources_invoice_order_parts (
    invoice_id BIGINT NOT NULL REFERENCES sources_invoices(id),
    order_id BIGINT NOT NULL,
    reservation_id BIGINT NOT NULL,
    allocated_cents BIGINT NOT NULL CHECK (allocated_cents > 0),
    PRIMARY KEY (invoice_id, order_id),
    FOREIGN KEY (reservation_id, order_id)
        REFERENCES sources_invoice_orders(invoice_id, order_id)
);
CREATE INDEX IF NOT EXISTS sources_invoice_order_parts_by_reservation
    ON sources_invoice_order_parts (reservation_id, order_id);
