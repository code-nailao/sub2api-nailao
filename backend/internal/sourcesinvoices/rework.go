package sourcesinvoices

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// Omitted means the original round. JSON and multipart use the same unsigned
// decimal representation. An explicit null must not act as the original round.
type reworkID int64

func (r *reworkID) UnmarshalJSON(raw []byte) error {
	n, err := strconv.ParseUint(string(raw), 10, 63)
	if err != nil || strconv.FormatUint(n, 10) != string(raw) {
		return errInput
	}
	*r = reworkID(n)
	return nil
}

const invoiceNeedsNumber = `(i.status='pending' OR (i.status='issued' AND i.rework_needs_number))`
const currentInvoiceNumber = `CASE WHEN i.rework_needs_number THEN '' ELSE i.number END`

const invoiceStateSQL = `SELECT i.user_id,i.amount_cents,i.fee_cents,i.status,` + currentInvoiceNumber + `,
    COALESCE(i.rework_id,0),` + invoiceNeedsNumber + `,` + invoiceHandedOff + `,i.terms IS NOT NULL
    FROM sources_invoices i WHERE i.id=$1`

type invoiceState struct {
	owner, total, fee                  int64
	status, number                     string
	round                              reworkID
	needsNumber, handedOff, configured bool
}

func readInvoiceState(row *sql.Row, expected reworkID) (invoiceState, error) {
	var s invoiceState
	err := row.Scan(&s.owner, &s.total, &s.fee, &s.status, &s.number, &s.round,
		&s.needsNumber, &s.handedOff, &s.configured)
	if err == nil && s.round != expected {
		return s, errFileVersion
	}
	return s, err
}

// An early check can avoid storage work, but the authoritative check must
// use a fresh statement after taking the invoice lock: a competing writer
// may have committed either the originals or the pictures in the meantime.
func checkRevision(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64, kind invoiceFileKind, expected string) error {
	var revision string
	var archived bool
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(string_agg(id::text,',' ORDER BY id),''),count(archived_rework_id)>0
        FROM `+kind.table()+` WHERE invoice_id=$1 AND published_at IS NOT NULL AND replaced_at IS NULL`, id).
		Scan(&revision, &archived); err != nil {
		return err
	}
	if archived || revision != expected {
		return errFileVersion
	}
	return nil
}

func (h *Handler) reopen(c *gin.Context, adminID int64) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	var body struct {
		Reason          string   `json:"reason"`
		Revision        string   `json:"revision"`
		PictureRevision string   `json:"picture_revision"`
		ReworkID        reworkID `json:"rework_id"`
	}
	if !decode(c, &body) {
		return nil, errInput
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if body.Reason == "" || !validNote(body.Reason) || body.Revision == "" ||
		!cleanText(body.Revision, 64) || !cleanText(body.PictureRevision, 64) {
		return nil, errInput
	}
	ctx := c.Request.Context()
	var round int64
	err = h.write(ctx, func(tx *sql.Tx) error {
		s, err := readInvoiceState(tx.QueryRowContext(ctx, invoiceStateSQL+" FOR UPDATE", id), body.ReworkID)
		if err != nil {
			return err
		}
		if s.status != "issued" || s.needsNumber {
			return errReviewed
		}
		if err := checkRevision(ctx, tx, id, originalFile, body.Revision); err != nil {
			return err
		}
		// Omission means "no pictures", not permission to withdraw a group
		// uploaded after this administrator opened the invoice.
		if err := checkRevision(ctx, tx, id, pictureFile, body.PictureRevision); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO sources_invoice_reworks
            (invoice_id,created_by,reason,previous_number,previous_reviewed_at,previous_reviewed_by,
             previous_finance_sent_at,previous_finance_sent_by)
            SELECT id,$2,$3,number,reviewed_at,reviewed_by,finance_sent_at,finance_sent_by
            FROM sources_invoices WHERE id=$1 RETURNING id`, id, adminID, body.Reason).Scan(&round); err != nil {
			return err
		}
		for _, kind := range []invoiceFileKind{originalFile, pictureFile} {
			if _, err := tx.ExecContext(ctx, `UPDATE `+kind.table()+`
				SET replaced_at=statement_timestamp(),archived_rework_id=$2
				WHERE invoice_id=$1 AND published_at IS NOT NULL AND replaced_at IS NULL`, id, round); err != nil {
				return err
			}
		}
		// Keep the issued row and its unique number intact until registration.
		// Neither the fee nor any reservation participates in this transition.
		_, err = tx.ExecContext(ctx, `UPDATE sources_invoices SET rework_id=$2,rework_needs_number=TRUE,
            finance_sent_at=NULL,finance_sent_by=NULL WHERE id=$1`, id, round)
		return err
	})
	if err != nil {
		return nil, err
	}
	return gin.H{"status": "issued", "stage": "unprocessed", "rework_id": round, "reworking": true}, nil
}

func registerRework(ctx context.Context, tx *sql.Tx, id, adminID int64, number string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE sources_invoices SET number=$2,reviewed_by=$3,
        reviewed_at=statement_timestamp(),rework_needs_number=FALSE WHERE id=$1`, id, number, adminID); err != nil {
		return err
	}
	return checkNumberHistory(ctx, tx, id, number)
}

// The existing unique index serializes current numbers. Check history in a
// separate READ COMMITTED statement *after* acquiring that number, so a
// concurrent correction cannot free it between a precheck and registration.
func checkNumberHistory(ctx context.Context, tx *sql.Tx, id int64, number string) error {
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources_invoice_reworks
        WHERE previous_number=$1 AND invoice_id<>$2)`, number, id).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return errNumberTaken
	}
	return nil
}
