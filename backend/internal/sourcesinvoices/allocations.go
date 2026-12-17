package sourcesinvoices

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/lib/pq"
)

// The original row remains the exclusive order reservation (also checked by
// refunds). A split reservation has a separate immutable line per application,
// including its first one. Whole and historical rows need no rewrite/backfill.
const invoiceLines = `invoice_lines AS NOT MATERIALIZED (
	SELECT l.invoice_id,l.order_id,l.order_no,l.paid_cents,l.invoice_id AS reservation_id,l.paid_cents AS allocated_cents
	FROM sources_invoice_orders l
	WHERE NOT EXISTS (SELECT 1 FROM sources_invoice_order_parts p
		WHERE p.reservation_id=l.invoice_id AND p.order_id=l.order_id)
	UNION ALL
	SELECT p.invoice_id,p.order_id,l.order_no,l.paid_cents,p.reservation_id,p.allocated_cents
	FROM sources_invoice_order_parts p
	JOIN sources_invoice_orders l ON l.invoice_id=p.reservation_id AND l.order_id=p.order_id
)`

var errInvoiceAmount = errors.New("请输入大于零且不超过所选订单可开票额度的金额")

// Only omission means the full available amount. JSON null, fractions and
// explicit zero are errors, never shorthand for a larger charge.
type invoiceAmount int64

func (a *invoiceAmount) UnmarshalJSON(data []byte) error {
	n, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || n < 1 || n > maxSafeInteger {
		return errInvoiceAmount
	}
	*a = invoiceAmount(n)
	return nil
}

// readLines sorts by oldest source, then by signed order ID. Keep zero lines
// in the quote so a changed selection invalidates confirmation, but never hold
// or persist an unused order.
func (l *lines) allocate(amount invoiceAmount) error {
	if amount == 0 {
		return nil
	}
	left := int64(amount)
	if left < 1 || left > l.maximum {
		return errInvoiceAmount
	}
	l.total = left
	for i := range l.items {
		line := &l.items[i]
		line.AllocatedCents = min(left, line.RemainingCents)
		left -= line.AllocatedCents
	}
	if left != 0 {
		return errUnavailable
	}
	return nil
}

func negativeIDs(ids []int64) []int64 {
	out := make([]int64, len(ids))
	for i, id := range ids {
		out[i] = -id
	}
	return out
}

func lockReservations(ctx context.Context, tx *sql.Tx, ids []int64) error {
	_, err := tx.ExecContext(ctx, `SELECT order_id FROM sources_invoice_orders
	    WHERE order_id=ANY($1) AND released_at IS NULL ORDER BY order_id FOR UPDATE`, pq.Array(ids))
	return err
}

func (l lines) reserve(ctx context.Context, tx *sql.Tx, invoiceID int64) error {
	var ids, paid, partIDs, reservations, allocated []int64
	var numbers []string
	for _, line := range l.items {
		if line.AllocatedCents == 0 {
			continue
		}
		anchor := line.reservation
		if anchor == 0 {
			anchor = invoiceID
			ids = append(ids, line.ID)
			numbers = append(numbers, line.Number)
			paid = append(paid, line.PaidCents)
		}
		if line.AllocatedCents < line.PaidCents {
			partIDs = append(partIDs, line.ID)
			reservations = append(reservations, anchor)
			allocated = append(allocated, line.AllocatedCents)
		}
	}
	if len(ids) > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO sources_invoice_orders (invoice_id,order_id,order_no,paid_cents)
            SELECT $1,* FROM unnest($2::bigint[],$3::text[],$4::bigint[])`,
			invoiceID, pq.Array(ids), pq.Array(numbers), pq.Array(paid)); err != nil {
			return err
		}
	}
	if len(partIDs) > 0 {
		// Older reviewers would release the entire reservation. Their status
		// update must fail atomically, even when another part is already issued.
		if _, err := tx.ExecContext(ctx, `INSERT INTO sources_invoice_split_reviews(invoice_id) VALUES ($1)`, invoiceID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO sources_invoice_order_parts(invoice_id,order_id,reservation_id,allocated_cents)
			SELECT $1,* FROM unnest($2::bigint[],$3::bigint[],$4::bigint[])`,
			invoiceID, pq.Array(partIDs), pq.Array(reservations), pq.Array(allocated))
		return err
	}
	return nil
}

func invoiceOrderIDs(ctx context.Context, tx *sql.Tx, invoiceID int64) ([]int64, error) {
	var ids pq.Int64Array
	err := tx.QueryRowContext(ctx, `WITH `+invoiceLines+` SELECT array_agg(order_id)
         FROM invoice_lines WHERE invoice_id=$1`, invoiceID).Scan(&ids)
	return ids, err
}

// Do not depend on still-valid payment evidence for a rejection. Lock the
// reservations in the same order as submission and re-read sibling statuses
// after waiting, including when the rejected invoice was the first claimant.
func releaseInvoice(ctx context.Context, tx *sql.Tx, invoiceID int64) error {
	ids, err := invoiceOrderIDs(ctx, tx, invoiceID)
	if err != nil {
		return err
	}
	if err = lockReservations(ctx, tx, ids); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH `+invoiceLines+`
	UPDATE sources_invoice_orders l SET released_at=now()
	WHERE l.released_at IS NULL AND (l.invoice_id,l.order_id) IN (
	    SELECT reservation_id,order_id FROM invoice_lines WHERE invoice_id=$1
	) AND NOT EXISTS (
	    SELECT 1 FROM sources_invoice_order_parts p JOIN sources_invoices i ON i.id=p.invoice_id
	    WHERE p.reservation_id=l.invoice_id AND p.order_id=l.order_id
	      AND i.status IN ('pending','issued') AND p.invoice_id<>$1
	)`, invoiceID)
	return err
}
