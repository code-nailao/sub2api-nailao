package sourcesinvoices

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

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

// Listing, stage filters and downloads must agree even when a legacy
// publisher leaves a file behind while a new round is awaiting its number.
const currentInvoiceFile = `NOT i.rework_needs_number AND f.replaced_at IS NULL AND f.archived_rework_id IS NULL`
const currentInvoiceAttachment = `f.invoice_id=i.id AND i.status='issued' AND f.published_at IS NOT NULL AND ` + currentInvoiceFile
const invoiceHandedOff = `(i.finance_sent_at IS NOT NULL OR i.finance_sent_by IS NOT NULL)`
const invoiceAttachmentJSON = `jsonb_build_object('id',f.id,'format',f.format,'size',f.size_bytes,'created_at',f.published_at)`
const invoiceDelivered = `EXISTS (SELECT 1 FROM sources_invoice_attachments f WHERE ` + currentInvoiceAttachment + `)`
const currentInvoicePicture = currentInvoiceFile + ` AND f.rework_id IS NOT DISTINCT FROM i.rework_id AND ` + invoiceDelivered

const invoiceReworkHistory = `COALESCE((SELECT jsonb_agg(jsonb_build_object(
    'id',r.id,'reason',r.reason,'created_at',r.created_at,'created_by',r.created_by,
    'previous_number',r.previous_number,'previous_reviewed_at',r.previous_reviewed_at,
    'attachments',COALESCE((SELECT jsonb_agg(` + invoiceAttachmentJSON + ` ORDER BY f.format DESC)
        FROM sources_invoice_attachments f WHERE f.invoice_id=r.invoice_id AND f.archived_rework_id=r.id
        AND f.published_at IS NOT NULL AND f.replaced_at IS NOT NULL),'[]'::jsonb),
    'pictures',COALESCE((SELECT jsonb_agg(` + invoiceAttachmentJSON + ` ORDER BY f.id)
        FROM sources_invoice_pictures f WHERE f.invoice_id=r.invoice_id AND f.archived_rework_id=r.id
        AND f.published_at IS NOT NULL AND f.replaced_at IS NOT NULL),'[]'::jsonb)
    ) ORDER BY r.id DESC) FROM sources_invoice_reworks r WHERE r.invoice_id=i.id),'[]'::jsonb)`

// Stage is a view of the existing review and publication state, never a billing status.
const invoiceStage = `CASE
    WHEN i.status='rejected' THEN 'rejected'
    WHEN ` + invoiceNeedsNumber + ` AND ` + invoiceHandedOff + ` THEN 'processing'
    WHEN ` + invoiceNeedsNumber + ` THEN 'unprocessed'
    WHEN ` + invoiceDelivered + ` THEN 'delivered'
    ELSE 'awaiting_delivery' END`

// OFFSET 0 keeps the lookup correlated so both arms of invoice_lines can
// use their invoice_id indexes instead of building the entire union first.
const invoicePage = `WITH ` + invoiceLines + `, ` + orderCatalog + `, candidates AS NOT MATERIALIZED (
    SELECT i.id,i.user_id,i.status,` + invoiceStage + ` AS stage FROM sources_invoices i
    WHERE ($1::bigint=0 OR i.user_id=$1)
        AND ($4::bigint=0 OR i.id=$4)
        -- As in the ticket inbox, only UID:<id> replaces text search.
        AND CASE WHEN $1=0 AND $5 ~* '^uid:[0-9]+$' THEN i.user_id::text=ltrim(substr($5,5),'0')
        ELSE $5='' OR strpos(lower(i.header->>'name'),lower($5))>0
            OR strpos(lower(` + currentInvoiceNumber + `),lower($5))>0 OR strpos(lower(i.email),lower($5))>0
            OR ($1=0 AND i.user_id::text=ltrim($5,'0'))
            OR ($1=0 AND EXISTS (SELECT 1 FROM users u WHERE u.id=i.user_id AND u.deleted_at IS NULL
                AND (strpos(lower(u.email),lower($5))>0 OR strpos(lower(u.username),lower($5))>0)))
            OR i.id::text=$5 OR EXISTS (
                SELECT 1 FROM invoice_lines l WHERE l.invoice_id=i.id
                    AND strpos(lower(l.order_no),lower($5))>0) END
), matches AS (
    SELECT id,user_id FROM candidates
    WHERE CASE
        WHEN $3 IN ('','pending','issued','rejected') THEN $3='' OR status=$3
        WHEN $3='open' THEN stage IN ('unprocessed','processing','awaiting_delivery')
        ELSE stage=$3 END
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
    SELECT i.id,jsonb_build_object(
        'id',i.id,'header',i.header,'amount_cents',i.amount_cents,
        'terms',CASE WHEN i.terms IS NOT NULL THEN jsonb_build_object(
            'item', i.terms->'item', 'category', i.terms->'category', 'tax_bps', i.terms->'tax_bps',
            'net_cents', i.terms->'net_cents', 'tax_cents', i.terms->'tax_cents',
            'fee_bps', COALESCE(i.terms->'fee_bps','0'::jsonb),'fee_cents', i.fee_cents,
            'fee_refunded', i.status='rejected' AND i.fee_cents>0 AND i.fee_refund_id IS NOT NULL,
            'processing_days', i.terms->'processing_days') ||
            CASE WHEN $1=0 THEN jsonb_build_object('seller', CASE WHEN i.terms->>'seller' IN ('default','tech')
                THEN i.terms->>'seller' ELSE 'other' END) ELSE '{}'::jsonb END END,
        'order_ids',COALESCE(details.order_ids,ARRAY[]::bigint[]),'lines',COALESCE(details.lines,'[]'::json),
        'status',i.status,'stage',` + invoiceStage + `,
        'reworking',i.rework_id IS NOT NULL AND NOT ` + invoiceDelivered + `,
        'finance_sent_at',i.finance_sent_at,'reviewed_at',CASE WHEN NOT i.rework_needs_number THEN i.reviewed_at END,
        'email',i.email,'note',i.note,'reason',i.reason,'number',` + currentInvoiceNumber + `,'created_at',i.created_at,
        'attachments',COALESCE((SELECT jsonb_agg(` + invoiceAttachmentJSON + ` ORDER BY f.format DESC)
            FROM sources_invoice_attachments f WHERE ` + currentInvoiceAttachment + `), '[]'::jsonb),
        'pictures',COALESCE((SELECT jsonb_agg(` + invoiceAttachmentJSON + ` ORDER BY f.id)
            FROM sources_invoice_pictures f WHERE f.invoice_id=i.id AND f.published_at IS NOT NULL
            AND ` + currentInvoicePicture + `), '[]'::jsonb)
    ) || CASE WHEN $1=0 THEN
        jsonb_build_object('finance_sent_by',i.finance_sent_by,'user_id',i.user_id,'rework_id',COALESCE(i.rework_id,0)) ||
        CASE WHEN u.id IS NOT NULL THEN jsonb_build_object('requester',jsonb_build_object(
            'email',u.email,'username',COALESCE(u.username,''))) ELSE '{}'::jsonb END ||
        CASE WHEN $4>0 THEN jsonb_build_object('reworks',` + invoiceReworkHistory + `) ELSE '{}'::jsonb END
    ELSE '{}'::jsonb END AS item
    FROM sources_invoices i LEFT JOIN details ON details.invoice_id=i.id
    LEFT JOIN users u ON $1=0 AND u.id=i.user_id AND u.deleted_at IS NULL
    WHERE i.id=ANY(ARRAY(SELECT id FROM subset))
)
SELECT json_build_object('items',COALESCE(json_agg(item ORDER BY id DESC),'[]'),
    'total',(SELECT count(*) FROM matches)) FROM page`

func (h *Handler) list(c *gin.Context, owner int64) (any, error) {
	for _, key := range []string{"status", "stage", "invoice_id", "q"} {
		if len(c.QueryArray(key)) > 1 {
			return nil, errInput
		}
	}
	filter := c.Query("status")
	switch filter {
	case "", "pending", "issued", "rejected":
	default:
		return nil, errInput
	}
	switch stage := c.Query("stage"); stage {
	case "":
	case "unprocessed", "processing", "awaiting_delivery", "delivered", "rejected", "open":
		if filter != "" {
			return nil, errInput
		}
		filter = stage
	default:
		return nil, errInput
	}
	var id int64
	if raw, ok := c.GetQuery("invoice_id"); ok {
		var err error
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, errInput
		}
	}
	return h.page(c, invoicePage, owner, receiptNetworks, filter, id)
}

// Record an offline handoff only. The conditional update serializes with both
// review paths and rechecks eligibility after waiting for another writer.
func (h *Handler) finance(c *gin.Context, adminID int64) (any, error) {
	id, err := pathID(c)
	if err != nil {
		return nil, err
	}
	var body struct {
		Confirmed bool     `json:"confirmed"`
		ReworkID  reworkID `json:"rework_id"`
	}
	if !decode(c, &body) || !body.Confirmed {
		return nil, errInput
	}
	ctx := c.Request.Context()
	var sentAt time.Time
	var status string
	err = h.db.QueryRowContext(ctx, `UPDATE sources_invoices i
        SET finance_sent_at=clock_timestamp(),finance_sent_by=$2
        WHERE i.id=$1 AND COALESCE(i.rework_id,0)=$3 AND `+invoiceNeedsNumber+` AND NOT `+invoiceHandedOff+`
        RETURNING status,finance_sent_at`, id, adminID, body.ReworkID).Scan(&status, &sentAt)
	if err == sql.ErrNoRows {
		var exists bool
		if err := h.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources_invoices WHERE id=$1)`, id).Scan(&exists); err != nil {
			return nil, err
		}
		if exists {
			return nil, errReviewed
		}
	}
	if err != nil {
		return nil, err
	}
	return gin.H{"status": status, "stage": "processing", "finance_sent_at": sentAt, "finance_sent_by": adminID,
		"rework_id": body.ReworkID, "reworking": body.ReworkID != 0}, nil
}

type decision struct {
	ReworkID           reworkID `json:"rework_id,omitempty"`
	ConfirmedTerms     bool     `json:"confirmed_terms,omitempty"`
	ConfirmedNotIssued bool     `json:"confirmed_not_issued,omitempty"`
	Status             string   `json:"status"`
	Number             string   `json:"number"`
	Reason             string   `json:"reason"`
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
		if d.Number == "" || !cleanText(d.Number, 64) || d.Reason != "" || d.ConfirmedNotIssued {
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
		s, err := readInvoiceState(tx.QueryRowContext(ctx, invoiceStateSQL+" FOR UPDATE", id), d.ReworkID)
		if err != nil {
			return err
		}
		if err := finishReview(ctx, tx, id, adminID, s, d); err != nil {
			return err
		}
		if s.status == "pending" && d.Status == "rejected" && s.fee > 0 {
			if err := changeInvoiceBalance(ctx, tx, s.owner, id, s.fee, true); err != nil {
				return err
			}
			refunded = s.owner
		}
		return nil
	})
	if refunded != 0 {
		h.invalidateBalance(ctx, refunded)
	}
	return nil, err
}

// Manual registration and first delivery both hold the invoice row lock.
// Only an initial decision can consume or release the original reservation.
func finishReview(ctx context.Context, tx *sql.Tx, id, adminID int64, s invoiceState, d decision) error {
	if !s.needsNumber || (s.status != "pending" && d.Status != "issued") {
		return errReviewed
	}
	if d.Status == "issued" {
		if s.configured && !d.ConfirmedTerms {
			return errInput
		}
		// Registration must never make an unexpected legacy publication
		// visible. The current upload, if any, is still an unpublished draft.
		if err := checkRevision(ctx, tx, id, originalFile, ""); err != nil {
			return err
		}
		if s.status == "issued" {
			return registerRework(ctx, tx, id, adminID, d.Number)
		}
		ids, err := invoiceOrderIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		b, err := splitOrders(ids)
		if err != nil {
			return errUnavailable
		}
		items, err := b.validate(ctx, tx, s.owner, id)
		if err != nil {
			return err
		}
		if items.total != s.total {
			return errUnavailable
		}
	} else {
		if s.handedOff && !d.ConfirmedNotIssued {
			return errConfirmNotIssued
		}
		// A refund or changed source must never prevent releasing a pending claim.
		if err := releaseInvoice(ctx, tx, id); err != nil {
			return err
		}
	}
	// This is the common completion path for review and file delivery.
	if _, err := tx.ExecContext(ctx, `DELETE FROM sources_invoice_split_reviews WHERE invoice_id=$1`, id); err != nil {
		return err
	}
	// The transaction may have started before the handoff it waited for.
	_, err := tx.ExecContext(ctx, `UPDATE sources_invoices
            SET status=$2,number=$3,reason=$4,reviewed_at=statement_timestamp(),reviewed_by=$5 WHERE id=$1`,
		id, d.Status, d.Number, d.Reason, adminID)
	if err == nil && d.Status == "issued" {
		return checkNumberHistory(ctx, tx, id, d.Number)
	}
	return err
}
