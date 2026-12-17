package sourcesinvoices

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

// Use the payment protocol catalog even for networks no longer enabled for
// checkout. A method name or a CNY-denominated quote alone proves no payment.
var receiptNetworks = func() string {
	networks := make(map[string]string)
	for _, network := range payment.BEPusdtNetworks() {
		networks[network.Method] = network.Network
	}
	data, _ := json.Marshal(networks)
	return string(data)
}()

// All queries use $1 for the authenticated owner (zero only for admins) and
// $2 for receipt networks. Keep the source keys and search labels identical
// for the lightweight page, eligibility filtering and selected-order reads.
const orderCatalog = `payment_catalog AS NOT MATERIALIZED (
    SELECT p.*,p.out_trade_no AS invoice_no FROM payment_orders p
    WHERE p.id>0 AND ($1::bigint=0 OR p.user_id=$1)
), credit_catalog AS NOT MATERIALIZED (
    SELECT c.*,(CASE WHEN c.source='transfer' THEN 'TR-' ELSE 'CR-' END)||c.id AS invoice_no
    FROM sources_invoice_credits c WHERE c.id>0 AND ($1=0 OR c.user_id=$1)
), deposit_catalog AS NOT MATERIALIZED (
    SELECT d.*,'AD-'||d.id AS invoice_no FROM sources_admin_deposits d
    WHERE d.id>0 AND ($1=0 OR d.user_id=$1)
)`

// A bounded scope always has two non-null arrays. Inlining it lets PostgreSQL
// use each source's primary key, including when the IDs come from a page CTE.
const selectedOrders = `, picked_payments AS (
    SELECT p.* FROM payment_catalog p CROSS JOIN scope WHERE p.id=ANY(scope.payments)
), picked_credits AS (
    SELECT c.* FROM credit_catalog c CROSS JOIN scope WHERE c.id=ANY(scope.credits)
), picked_deposits AS (
    SELECT d.* FROM deposit_catalog d CROSS JOIN scope WHERE d.id=ANY(scope.credits)
)`

// paymentEvidence persists the verified receipt even when an interrupted
// creation left no crypto_payment snapshot. Match it to the original binding,
// never to live provider settings. The fiat quote only verifies the payment.
// For native USDT the invoice basis is the credited principal, in CNY.
const orderBasis = `, payments AS (
    SELECT p.id,p.user_id,p.invoice_no AS order_no,p.created_at,p.order_type,p.status,p.amount,p.pay_amount,
        p.bonus_amount,p.paid_at,p.completed_at,p.payment_trade_no,p.payment_type,
        p.refund_amount,p.refund_at,p.refund_requested_at,p.force_refund,
        p.refund_reason,p.refund_request_reason,p.refund_requested_by,
        COALESCE(p.provider_key,p.provider_snapshot->>'provider_key') AS provider,
        p.provider_snapshot->>'provider_key' AS frozen_provider,
        p.provider_snapshot->>'currency' AS frozen_currency,
        p.provider_snapshot#>>'{recharge_pricing,currency}' AS quote_currency,
        COALESCE(r.currency,p.provider_snapshot->>'currency',
            p.provider_snapshot#>>'{recharge_pricing,currency}','') AS currency,
        p.payment_type LIKE '%usdt%' OR p.provider_key='bepusdt'
            OR p.provider_snapshot->>'provider_key'='bepusdt' OR p.provider_snapshot ? 'crypto_payment'
            OR starts_with(p.out_trade_no,'MAIN_USDT_') OR r.chain_identity IS NOT NULL AS crypto,
        r.id IS NOT NULL AS has_receipt,
        r.provider_key AS receipt_provider,
        r.payment_type=p.payment_type
            AND r.trade_id=p.payment_trade_no AND r.evidence->>'order_id'=p.out_trade_no
            AND r.namespace<>'' AND r.namespace=COALESCE(p.provider_snapshot->>'payment_namespace',r.namespace)
            AND CASE WHEN r.amount ~ '^[0-9]+([.][0-9]+)?$' THEN r.amount::numeric=p.pay_amount ELSE false END
            AS receipt_matches,
        r.provider_key='bepusdt' AND r.currency='CNY' AND btrim(r.chain_identity)<>''
            AND starts_with(p.out_trade_no,'MAIN_USDT_')
            AND r.evidence->>'asset'='USDT' AND btrim(r.evidence->>'transaction_hash')<>''
            AND btrim(r.evidence->>'address')<>'' AND btrim(r.evidence->>'chain_amount')<>''
            AND r.evidence->>'network'=($2::jsonb->>p.payment_type)
            AND r.evidence->>'trade_id'=r.trade_id AND r.evidence->>'currency'=r.currency
            AND r.evidence->>'amount'=r.amount
            AND (p.provider_instance_id IS NULL OR p.provider_snapshot->>'provider_instance_id' IS NULL
                OR p.provider_instance_id=p.provider_snapshot->>'provider_instance_id')
            AND ((p.provider_snapshot->>'payment_namespace' IS NULL AND p.provider_snapshot->>'provider_version_id' IS NULL)
                OR (p.provider_snapshot->>'payment_namespace'=r.namespace
                    AND p.provider_snapshot->>'provider_version_id' ~ '^[1-9][0-9]*$'))
            AND (p.provider_snapshot->'crypto_payment' IS NULL OR (
                p.provider_snapshot#>>'{crypto_payment,asset}'='USDT'
                AND p.provider_snapshot#>>'{crypto_payment,fiat}'='CNY'
                AND p.provider_snapshot#>>'{crypto_payment,trade_id}'=r.trade_id
                AND p.provider_snapshot#>>'{crypto_payment,network}'=r.evidence->>'network'
                AND p.provider_snapshot#>>'{crypto_payment,chain_amount}'=r.evidence->>'chain_amount'
                AND p.provider_snapshot#>>'{crypto_payment,address}'=r.evidence->>'address'))
            AS native_receipt
    FROM picked_payments p LEFT JOIN payment_receipts r ON r.order_id=p.id
), priced AS (
    SELECT payments.*, (CASE WHEN provider='bepusdt' THEN amount-bonus_amount ELSE pay_amount END)*100 AS cents
    FROM payments
), sources AS (
    SELECT id,user_id,order_no,created_at,
        CASE WHEN paid_at IS NOT NULL AND cents BETWEEN 1 AND 9007199254740991 THEN cents::bigint ELSE 0 END AS paid_cents,
        CASE WHEN bonus_amount='NaN' THEN 0 ELSE bonus_amount END AS bonus, currency,
        CASE
            WHEN status LIKE '%REFUND%' OR refund_amount<>0 OR refund_at IS NOT NULL
                OR refund_requested_at IS NOT NULL OR force_refund OR refund_reason<>''
                OR refund_request_reason<>'' OR refund_requested_by<>'' THEN 'refund'
            WHEN status<>'COMPLETED' OR paid_at IS NULL OR completed_at IS NULL THEN 'unpaid'
            WHEN order_type<>'balance' OR amount='NaN' OR amount<=bonus_amount OR bonus_amount<0
                OR pay_amount*100 NOT BETWEEN 1 AND 9007199254740991
                OR cents NOT BETWEEN 1 AND 9007199254740991 THEN 'unavailable'
            WHEN currency<>'CNY' OR frozen_currency<>'CNY' OR quote_currency<>'CNY' THEN 'currency'
            WHEN btrim(order_no)='' OR btrim(payment_trade_no)='' OR provider IS NULL
                OR provider<>frozen_provider THEN 'unavailable'
            WHEN provider='bepusdt' AND native_receipt AND receipt_matches THEN ''
            WHEN crypto THEN 'currency'
            WHEN provider='easypay' AND receipt_provider=provider AND payment_type IN ('alipay','wxpay')
                AND receipt_matches THEN ''
            WHEN has_receipt THEN 'unavailable'
            WHEN provider='wxpay' AND payment_type IN ('wxpay','wxpay_direct') THEN ''
            WHEN provider='alipay' AND payment_type IN ('alipay','alipay_direct') THEN ''
            WHEN provider='stripe' AND payment_type IN ('stripe','card','link','wxpay','alipay') THEN ''
            WHEN provider='airwallex' AND payment_type='airwallex' THEN ''
            ELSE 'unavailable'
        END AS issue
    FROM priced
    -- A legacy writer could have registered an automatic deposit. A conflict
    -- must block both IDs, even if one has already been claimed.
    UNION ALL
    SELECT -c.id, c.user_id, c.invoice_no, c.created_at,
        CASE WHEN c.source='u' THEN c.principal_cents ELSE c.paid_cents END, c.bonus_cents::numeric/100,
        CASE WHEN c.source IN ('transfer','u') THEN 'CNY' ELSE '' END,
        CASE WHEN EXISTS (SELECT 1 FROM sources_admin_deposits d WHERE d.adjustment_id=c.adjustment_id)
                 THEN 'unavailable'
             WHEN c.source='u' AND c.principal_cents BETWEEN 1 AND 9007199254740991 THEN ''
             WHEN c.source='transfer' AND c.paid_cents BETWEEN 1 AND 9007199254740991 THEN ''
             ELSE 'unavailable' END
    FROM picked_credits c
    UNION ALL
    SELECT -d.id, d.user_id, d.invoice_no, d.created_at, d.principal_cents, d.bonus_cents::numeric/100, 'CNY',
        CASE WHEN d.principal_cents BETWEEN 1 AND 9007199254740991
                 AND NOT EXISTS (SELECT 1 FROM sources_invoice_credits c WHERE c.adjustment_id=d.adjustment_id)
             THEN '' ELSE 'unavailable' END
    FROM picked_deposits d
)`

// On bounded reads start at the active reservation index. The per-reservation
// aggregate then runs only for selected orders that actually have a claim.
const selectedTotals = `, totals AS (
    SELECT l.invoice_id,l.order_id,l.paid_cents,l.order_no,a.*
    FROM sources_invoice_orders l
    CROSS JOIN LATERAL (
        SELECT min(i.user_id) AS first_owner,max(i.user_id) AS last_owner,
            COALESCE(sum(f.allocated_cents) FILTER (WHERE i.status='issued'),0)::bigint AS issued,
            COALESCE(sum(f.allocated_cents) FILTER (WHERE i.status='pending'),0)::bigint AS pending
        FROM invoice_lines f JOIN sources_invoices i ON i.id=f.invoice_id
        WHERE f.reservation_id=l.invoice_id AND f.order_id=l.order_id
    ) a
    WHERE l.released_at IS NULL AND l.order_id=ANY(ARRAY(SELECT id FROM sources))
)`

// Both extremes must match the owner, including on rejected parts.
const orderBalances = `, balances AS (
    SELECT s.*, a.invoice_id AS reservation_id, COALESCE(a.issued,0) AS issued_cents,
        COALESCE(a.pending,0) AS pending_cents,
        CASE WHEN s.issue<>'' THEN s.issue
             WHEN a.invoice_id IS NOT NULL AND (a.paid_cents<>s.paid_cents OR a.order_no<>s.order_no
               OR a.first_owner<>s.user_id OR a.last_owner<>s.user_id OR a.issued+a.pending NOT BETWEEN 1 AND s.paid_cents)
             THEN 'unavailable' ELSE '' END AS blocked
    FROM sources s LEFT JOIN totals a ON a.order_id=s.id
), checked AS (
    SELECT b.*,
        CASE WHEN blocked='' THEN paid_cents-issued_cents-pending_cents ELSE 0 END AS remaining_cents,
        CASE WHEN blocked<>'' THEN blocked
             WHEN paid_cents>issued_cents+pending_cents THEN ''
             WHEN pending_cents>0 THEN 'occupied' ELSE 'issued' END AS reason
    FROM balances b
)`

const orderSources = `WITH ` + invoiceLines + `, ` + orderCatalog + `, scope AS NOT MATERIALIZED (
    SELECT $3::bigint[] AS payments, $4::bigint[] AS credits
)` + selectedOrders + orderBasis + selectedTotals + orderBalances

const orderSearchUsers = `, matching_users AS (
    SELECT id FROM users CROSS JOIN search WHERE $1=0 AND q<>'' AND strpos(lower(email),q)>0
)`

const orderSearch = `(q='' OR strpos(lower(s.invoice_no),q)>0 OR s.user_id IN (SELECT id FROM matching_users))`

const orderPageResult = `, page AS (
    SELECT s.id,s.order_no,s.paid_cents,s.bonus,s.currency,s.reason='' AS eligible,s.reason,s.created_at,
        s.issued_cents,s.pending_cents,s.remaining_cents,
        CASE WHEN $1=0 THEN s.user_id END AS user_id,
        CASE WHEN $1=0 THEN COALESCE(u.email,'') END AS user_email
    FROM page_rows s LEFT JOIN users u ON $1=0 AND u.id=s.user_id
)
SELECT json_build_object('items',COALESCE(json_agg(json_strip_nulls(row_to_json(page)) ORDER BY created_at DESC,id DESC),'[]'),
    'total',(SELECT count(*) FROM matches))
FROM page`

// Without an eligibility filter, count and sort only the keys. Receipt
// validation and live balances are needed for the current page alone.
const orderPage = `WITH ` + invoiceLines + `, ` + orderCatalog + `, search AS NOT MATERIALIZED (
    SELECT lower($3) AS q
)` + orderSearchUsers + `, matches AS (
    SELECT s.id,s.created_at FROM (
        SELECT id,user_id,invoice_no,created_at FROM payment_catalog
        UNION ALL SELECT -id,user_id,invoice_no,created_at FROM credit_catalog
        UNION ALL SELECT -id,user_id,invoice_no,created_at FROM deposit_catalog
    ) s CROSS JOIN search WHERE ` + orderSearch + `
), subset AS (
    SELECT id FROM matches ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5
), scope AS NOT MATERIALIZED (
    SELECT ARRAY(SELECT id FROM subset WHERE id>0) AS payments,
           ARRAY(SELECT -id FROM subset WHERE id<0) AS credits
)` + selectedOrders + orderBasis + selectedTotals + orderBalances + `, page_rows AS (
    SELECT * FROM checked
)` + orderPageResult

// Eligibility changes both the page and the total. Push the search into
// each source before checking the evidence and aggregating reservations.
const eligibleSources = `WITH ` + orderCatalog + `, search AS NOT MATERIALIZED (
    SELECT lower($4) AS q
)` + orderSearchUsers + `, picked_payments AS (
    SELECT s.* FROM payment_catalog s CROSS JOIN search WHERE ` + orderSearch + `
), picked_credits AS (
    SELECT s.* FROM credit_catalog s CROSS JOIN search WHERE ` + orderSearch + `
), picked_deposits AS (
    SELECT s.* FROM deposit_catalog s CROSS JOIN search WHERE ` + orderSearch + `
)` + orderBasis

// Eligibility searches may match the entire catalog. Aggregate as a set
// without building an unbounded ID array. The left join follows invoiceLines:
// a whole-order reservation contributes its principal only if it has no parts.
const eligibleTotals = `, totals AS (
    SELECT l.invoice_id,l.order_id,l.paid_cents,l.order_no,
        min(i.user_id) AS first_owner,max(i.user_id) AS last_owner,
        COALESCE(sum(COALESCE(p.allocated_cents,l.paid_cents)) FILTER (WHERE i.status='issued'),0)::bigint AS issued,
        COALESCE(sum(COALESCE(p.allocated_cents,l.paid_cents)) FILTER (WHERE i.status='pending'),0)::bigint AS pending
    FROM sources_invoice_orders l
    LEFT JOIN sources_invoice_order_parts p ON p.reservation_id=l.invoice_id AND p.order_id=l.order_id
    JOIN sources_invoices i ON i.id=COALESCE(p.invoice_id,l.invoice_id)
    WHERE l.released_at IS NULL`

const eligiblePageResult = `
    GROUP BY l.invoice_id,l.order_id
)` + orderBalances + `, matches AS (
    SELECT * FROM checked WHERE (reason='')=$3::boolean
), page_rows AS (
    SELECT * FROM matches ORDER BY created_at DESC,id DESC LIMIT $5 OFFSET $6
)` + orderPageResult

// The unfiltered admin query can skip the membership check, so PostgreSQL
// need not materialize or re-read all sources to find live reservations.
const eligibleOrderPage = eligibleSources + eligibleTotals + `
        AND l.order_id IN (SELECT id FROM sources)` + eligiblePageResult
const allEligibleOrderPage = eligibleSources + eligibleTotals + eligiblePageResult

func (h *Handler) orders(c *gin.Context, uid int64) (any, error) {
	query := orderPage
	args := []any{uid, receiptNetworks}
	switch eligible := c.Query("eligible"); eligible {
	case "":
	case "true", "false":
		query = eligibleOrderPage
		if uid == 0 && c.Query("q") == "" {
			query = allEligibleOrderPage
		}
		args = append(args, eligible == "true")
	default:
		return nil, errInput
	}
	raw, err := h.page(c, query, args...)
	if err != nil || uid == 0 {
		return raw, err
	}
	var page struct {
		Items              json.RawMessage `json:"items"`
		Total              int64           `json:"total"`
		MinimumAmountCents int64           `json:"minimum_amount_cents"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	// This hint keeps selection independent of quotes, buyer details and the
	// wallet. Only the list may fall back if the policy cannot be read.
	policy, _, err := scanInvoicePolicy(h.db.QueryRowContext(c.Request.Context(), selectInvoicePolicy, invoicePolicyKey))
	if err != nil {
		page.MinimumAmountCents = defaultMinimumAmountCents
	} else {
		page.MinimumAmountCents = policy.MinimumAmountCents
	}
	return page, nil
}

const maxOrders = 100
const maxSafeInteger = 1<<53 - 1

type basket struct {
	payments, credits []int64
}

func splitOrders(ids []int64) (basket, error) {
	// Empty arrays match no IDs. NULL is reserved for the unfiltered list query.
	b := basket{payments: []int64{}, credits: []int64{}}
	seen := make(map[int64]bool)
	for _, id := range ids {
		if id == 0 || id < -maxSafeInteger || id > maxSafeInteger {
			return b, errInput
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if len(seen) > maxOrders {
			return b, errInput
		}
		if id > 0 {
			b.payments = append(b.payments, id)
		} else {
			b.credits = append(b.credits, -id)
		}
	}
	if len(seen) == 0 {
		return b, errInput
	}
	return b, nil
}

type lines struct {
	items   []quoteLine
	total   int64
	maximum int64
}

// Lock all sources in a fixed order. The following separate READ COMMITTED
// statement sees claims and refund changes committed while waiting for a lock.
func (b basket) validate(ctx context.Context, tx *sql.Tx, uid, invoiceID int64) (lines, error) {
	var result lines
	orders, credits := pq.Array(b.payments), pq.Array(b.credits)
	// Reject missing rows before re-reading, even if a matching source could
	// be inserted or reassigned to this user between the two statements.
	lock := func(query string, ids any, expected int) error {
		if expected == 0 {
			return nil
		}
		var locked int
		if err := tx.QueryRowContext(ctx, query, uid, ids).Scan(&locked); err != nil {
			return err
		}
		if locked != expected {
			return errUnavailable
		}
		return nil
	}
	if err := lock(`SELECT count(*) FROM (
        SELECT id FROM payment_orders WHERE user_id=$1 AND id=ANY($2)
        ORDER BY id FOR UPDATE) locked`, orders, len(b.payments)); err != nil {
		return result, err
	}
	// Both tables draw from one sequence. A negative ID must identify
	// exactly one row, including when a request mixes the two generations.
	if err := lock(`WITH manual AS (
        SELECT id FROM sources_invoice_credits WHERE user_id=$1 AND id=ANY($2) ORDER BY id FOR UPDATE
    ), deposits AS (
        SELECT id FROM sources_admin_deposits WHERE user_id=$1 AND id=ANY($2) ORDER BY id FOR UPDATE
    )
    SELECT count(*) FROM (
        SELECT id FROM (SELECT id FROM manual UNION ALL SELECT id FROM deposits) locked
        GROUP BY id HAVING count(*)=1
    ) unique_sources`, credits, len(b.credits)); err != nil {
		return result, err
	}
	// Reviewers release a reservation without requiring a still-valid payment.
	// Lock it after the sources and before reading amounts or charging the wallet.
	if err := lockReservations(ctx, tx, append(append([]int64{}, b.payments...), negativeIDs(b.credits)...)); err != nil {
		return result, err
	}
	return b.readLines(ctx, tx, uid, invoiceID)
}

// readLines uses the same eligibility and amount rules for a preview and a claim.
// A preview is read-only. Only validate takes row locks for submission or issuance.
func (b basket) readLines(ctx context.Context, tx *sql.Tx, uid, invoiceID int64) (lines, error) {
	var result lines
	orders, credits := pq.Array(b.payments), pq.Array(b.credits)
	rows, err := tx.QueryContext(ctx, orderSources+`
        SELECT c.id,c.order_no,c.paid_cents,c.issued_cents,c.pending_cents,c.remaining_cents,
               COALESCE(c.reservation_id,0),
               CASE WHEN $5::bigint=0 THEN c.remaining_cents ELSE f.allocated_cents END
        FROM checked c LEFT JOIN invoice_lines f
            ON f.invoice_id=$5 AND f.order_id=c.id AND f.reservation_id=c.reservation_id
        WHERE c.blocked='' AND (($5=0 AND c.remaining_cents>0) OR
                ($5<>0 AND f.invoice_id=$5 AND f.allocated_cents<=c.pending_cents))
        ORDER BY c.created_at,c.id`, uid, receiptNetworks, orders, credits, invoiceID)
	if err != nil {
		return result, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var line quoteLine
		if err := rows.Scan(&line.ID, &line.Number, &line.PaidCents, &line.IssuedCents, &line.PendingCents,
			&line.RemainingCents, &line.reservation, &line.AllocatedCents); err != nil {
			return result, err
		}
		if line.AllocatedCents <= 0 || line.AllocatedCents > maxSafeInteger-result.total {
			return result, errUnavailable
		}
		result.items = append(result.items, line)
		result.total += line.AllocatedCents
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if len(result.items) != len(b.payments)+len(b.credits) {
		return result, errUnavailable
	}
	result.maximum = result.total
	return result, nil
}
