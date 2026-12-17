package sourcesinvoices

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type application struct {
	RequestID       string        `json:"request_id,omitempty"`
	ConfirmedFee    bool          `json:"confirmed_fee,omitempty"`
	RuleID          string        `json:"rule_id,omitempty"`
	PreviewRevision string        `json:"preview_revision,omitempty"`
	HeaderID        int64         `json:"header_id"`
	OrderIDs        []int64       `json:"order_ids"`
	AmountCents     invoiceAmount `json:"amount_cents,omitempty"`
	Email           string        `json:"email"`
	Note            string        `json:"note"`
}

func (h *Handler) apply(c *gin.Context, uid int64) (any, error) {
	var a application
	if !decode(c, &a) || a.HeaderID <= 0 || (a.AmountCents != 0 && (a.RequestID == "" || a.PreviewRevision == "")) {
		return nil, errInput
	}
	a.Note = strings.TrimSpace(a.Note)
	a.Email = strings.TrimSpace(a.Email)
	if (a.Email != "" && !validEmail(a.Email)) || !validNote(a.Note) {
		return nil, errInput
	}
	b, err := splitOrders(a.OrderIDs)
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	var charged bool
	err = h.write(ctx, func(tx *sql.Tx) error {
		var buyer header
		if err := buyer.scan(tx.QueryRowContext(ctx, headerSelect+` AND id=$2 FOR SHARE`, uid, a.HeaderID)); err != nil {
			return err
		}
		snapshot, err := json.Marshal(buyer)
		if err != nil {
			return err
		}
		items, err := b.validate(ctx, tx, uid, 0)
		if err != nil {
			return err
		}
		// Old clients without a quote may only claim untouched orders in full.
		if a.PreviewRevision == "" {
			for _, line := range items.items {
				if line.RemainingCents != line.PaidCents {
					return errPreviewChanged
				}
			}
		}
		if err := items.allocate(a.AmountCents); err != nil {
			return errPreviewChanged
		}
		terms, err := verifyApplication(ctx, tx, uid, items, buyer, a)
		if err != nil {
			return err
		}
		var invoiceID, fee int64
		var captured any
		if terms != nil {
			data, err := json.Marshal(terms)
			if err != nil {
				return err
			}
			captured = string(data)
			fee = terms.FeeCents
		}
		if err = tx.QueryRowContext(ctx, `INSERT INTO sources_invoices
             (user_id,header,amount_cents,email,note,terms,request_id,fee_cents)
             VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,$8)
             ON CONFLICT (user_id, request_id) WHERE request_id IS NOT NULL DO NOTHING RETURNING id`,
			uid, string(snapshot), items.total, a.Email, a.Note, captured, a.RequestID, fee).Scan(&invoiceID); err != nil {
			if err == sql.ErrNoRows {
				return errAlreadySubmitted
			}
			return err
		}
		if fee > 0 {
			if err := changeInvoiceBalance(ctx, tx, uid, invoiceID, fee, false); err != nil {
				return err
			}
			charged = true
		}
		return items.reserve(ctx, tx, invoiceID)
	})
	if charged {
		h.invalidateBalance(ctx, uid)
	}
	return nil, err
}

// OFFSET 0 keeps the lookup correlated so both arms of invoice_lines can
// use their invoice_id indexes instead of building the entire union first.
const invoicePage = `WITH ` + invoiceLines + `, ` + orderCatalog + `, matches AS (
    SELECT i.id,i.user_id FROM sources_invoices i
    WHERE ($1::bigint=0 OR i.user_id=$1) AND ($3='' OR i.status=$3)
        AND ($4::bigint=0 OR i.id=$4)
        AND ($5='' OR strpos(lower(i.header->>'name'),lower($5))>0
            OR strpos(lower(i.number),lower($5))>0 OR strpos(lower(i.email),lower($5))>0
            OR i.id::text=$5 OR EXISTS (
                SELECT 1 FROM invoice_lines l WHERE l.invoice_id=i.id
                    AND strpos(lower(l.order_no),lower($5))>0))
), subset AS (
    SELECT id,user_id FROM matches ORDER BY id DESC LIMIT $6 OFFSET $7
), selected AS (
    SELECT f.* FROM subset m CROSS JOIN LATERAL (
        SELECT * FROM invoice_lines WHERE invoice_id=m.id OFFSET 0
    ) f
), scope AS NOT MATERIALIZED (
    SELECT ARRAY(SELECT DISTINCT order_id FROM selected WHERE order_id>0) AS payments,
           ARRAY(SELECT DISTINCT -order_id FROM selected WHERE order_id<0) AS credits
)` + selectedOrders + orderBasis + selectedTotals + orderBalances + `, details AS (
    SELECT f.invoice_id,array_agg(f.order_id ORDER BY f.order_id) AS order_ids,
        json_agg(json_build_object('id',f.order_id,'order_no',f.order_no,'paid_cents',f.paid_cents,
            'allocated_cents',f.allocated_cents,'issued_cents',COALESCE(c.issued_cents,0),
            'pending_cents',COALESCE(c.pending_cents,0),'remaining_cents',COALESCE(c.remaining_cents,0))
            ORDER BY c.created_at,f.order_id) AS lines
    FROM selected f JOIN subset a ON a.id=f.invoice_id
    LEFT JOIN checked c ON c.id=f.order_id AND c.user_id=a.user_id AND c.order_no=f.order_no
    GROUP BY f.invoice_id
), page AS (
    SELECT i.id,i.header,i.amount_cents,
        CASE WHEN i.terms IS NOT NULL THEN jsonb_build_object(
            'item', i.terms->'item', 'category', i.terms->'category', 'tax_bps', i.terms->'tax_bps',
            'net_cents', i.terms->'net_cents', 'tax_cents', i.terms->'tax_cents',
            'fee_bps', COALESCE(i.terms->'fee_bps','0'::jsonb),'fee_cents', i.fee_cents,
            'fee_refunded', i.status='rejected' AND i.fee_cents>0 AND i.fee_refund_id IS NOT NULL,
            'processing_days', i.terms->'processing_days') ||
            CASE WHEN $1=0 THEN jsonb_build_object('seller', CASE WHEN i.terms->>'seller' IN ('default','tech')
                THEN i.terms->>'seller' ELSE 'other' END) ELSE '{}'::jsonb END END AS terms,
        COALESCE(details.order_ids,ARRAY[]::bigint[]) AS order_ids, COALESCE(details.lines,'[]'::json) AS lines,
        i.status,i.email,i.note,i.reason,i.number,i.created_at,
        COALESCE((SELECT json_agg(json_build_object(
            'id',f.id,'format',f.format,'size',f.size_bytes,'created_at',f.published_at)
            ORDER BY f.format DESC)
            FROM sources_invoice_attachments f WHERE f.invoice_id=i.id AND i.status='issued'
            AND f.published_at IS NOT NULL AND f.replaced_at IS NULL), '[]'::json) AS attachments
    FROM sources_invoices i LEFT JOIN details ON details.invoice_id=i.id
    WHERE i.id=ANY(ARRAY(SELECT id FROM subset))
)
SELECT json_build_object('items',COALESCE(json_agg(page ORDER BY id DESC),'[]'),
    'total',(SELECT count(*) FROM matches)) FROM page`

func (h *Handler) list(c *gin.Context, owner int64) (any, error) {
	status := c.Query("status")
	switch status {
	case "", "pending", "issued", "rejected":
		var id int64
		if raw, ok := c.GetQuery("invoice_id"); ok {
			var err error
			id, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				return nil, errInput
			}
		}
		return h.page(c, invoicePage, owner, receiptNetworks, status, id)
	default:
		return nil, errInput
	}
}

type decision struct {
	ConfirmedTerms bool   `json:"confirmed_terms,omitempty"`
	Status         string `json:"status"`
	Number         string `json:"number"`
	Reason         string `json:"reason"`
}

func (h *Handler) review(c *gin.Context, adminID int64) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	var d decision
	if !decode(c, &d) {
		return nil, errInput
	}
	d.Number = strings.TrimSpace(d.Number)
	d.Reason = strings.TrimSpace(d.Reason)
	switch d.Status {
	case "issued":
		if d.Number == "" || !cleanText(d.Number, 64) || d.Reason != "" {
			return nil, errInput
		}
	case "rejected":
		if d.Reason == "" || !validNote(d.Reason) || d.Number != "" {
			return nil, errInput
		}
	default:
		return nil, errInput
	}
	ctx := c.Request.Context()
	var refunded int64
	err = h.write(ctx, func(tx *sql.Tx) error {
		var uid, total, fee int64
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT user_id,amount_cents,status,fee_cents FROM sources_invoices
            WHERE id=$1 FOR UPDATE`, id).Scan(&uid, &total, &status, &fee); err != nil {
			return err
		}
		if status != "pending" {
			return errReviewed
		}
		if err := finishReview(ctx, tx, id, uid, total, adminID, d); err != nil {
			return err
		}
		if d.Status == "rejected" && fee > 0 {
			if err := changeInvoiceBalance(ctx, tx, uid, id, fee, true); err != nil {
				return err
			}
			refunded = uid
		}
		return nil
	})
	if refunded != 0 {
		h.invalidateBalance(ctx, refunded)
	}
	return nil, err
}

// Both manual registration and file delivery must claim the same invoice row
// and revalidate the original orders before issuing.
func finishReview(ctx context.Context, tx *sql.Tx, id, uid, total, adminID int64, d decision) error {
	if d.Status == "issued" {
		if !d.ConfirmedTerms {
			var configured bool
			if err := tx.QueryRowContext(ctx, `SELECT terms IS NOT NULL FROM sources_invoices WHERE id=$1`, id).Scan(&configured); err != nil {
				return err
			}
			if configured {
				return errInput
			}
		}
		ids, err := invoiceOrderIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		b, err := splitOrders(ids)
		if err != nil {
			return errUnavailable
		}
		items, err := b.validate(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if items.total != total {
			return errUnavailable
		}
	} else {
		// A refund or changed source must never prevent releasing a pending claim.
		if err := releaseInvoice(ctx, tx, id); err != nil {
			return err
		}
	}
	// This is the common completion path for review and file delivery.
	if _, err := tx.ExecContext(ctx, `DELETE FROM sources_invoice_split_reviews WHERE invoice_id=$1`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE sources_invoices
            SET status=$2,number=$3,reason=$4,reviewed_at=now(),reviewed_by=$5 WHERE id=$1`,
		id, d.Status, d.Number, d.Reason, adminID)
	return err
}
