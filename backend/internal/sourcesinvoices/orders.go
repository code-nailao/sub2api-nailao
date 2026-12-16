package sourcesinvoices

import (
	"context"
	"database/sql"

	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

// Never use the payment display's default currency. A crypto quote may itself
// be denominated in CNY. Require a known fiat route and consistent evidence.
const orderSources = `WITH payments AS (
    SELECT p.id,p.out_trade_no AS order_no,p.created_at,p.order_type,p.status,p.amount,p.pay_amount,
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
        r.provider_key='easypay' AND r.payment_type=p.payment_type
            AND r.trade_id=p.payment_trade_no AND r.evidence->>'order_id'=p.out_trade_no
            AND r.namespace<>'' AND r.namespace=COALESCE(p.provider_snapshot->>'payment_namespace',r.namespace)
            AND CASE WHEN r.amount ~ '^[0-9]+([.][0-9]+)?$' THEN r.amount::numeric=p.pay_amount ELSE false END
            AS receipt_matches
    FROM payment_orders p LEFT JOIN payment_receipts r ON r.order_id=p.id
    WHERE p.user_id=$1 AND p.id>0 AND ($2::bigint[] IS NULL OR p.id=ANY($2))
), sources AS (
    SELECT id,order_no,created_at,
        CASE WHEN paid_at IS NOT NULL AND pay_amount*100 BETWEEN 1 AND 9007199254740991 THEN (pay_amount*100)::bigint ELSE 0 END AS paid_cents,
        CASE WHEN bonus_amount='NaN' THEN 0 ELSE bonus_amount END AS bonus, currency,
        CASE
            WHEN status LIKE '%REFUND%' OR refund_amount<>0 OR refund_at IS NOT NULL
                OR refund_requested_at IS NOT NULL OR force_refund OR refund_reason<>''
                OR refund_request_reason<>'' OR refund_requested_by<>'' THEN 'refund'
            WHEN status<>'COMPLETED' OR paid_at IS NULL OR completed_at IS NULL THEN 'unpaid'
            WHEN order_type<>'balance' OR amount='NaN' OR amount<=bonus_amount OR bonus_amount<0
                OR pay_amount*100 NOT BETWEEN 1 AND 9007199254740991 THEN 'unavailable'
            WHEN crypto OR currency<>'CNY' OR frozen_currency<>'CNY' OR quote_currency<>'CNY' THEN 'currency'
            WHEN btrim(order_no)='' OR btrim(payment_trade_no)='' OR provider IS NULL
                OR provider<>frozen_provider THEN 'unavailable'
            WHEN provider='easypay' AND payment_type IN ('alipay','wxpay') AND receipt_matches THEN ''
            WHEN has_receipt THEN 'unavailable'
            WHEN provider='wxpay' AND payment_type IN ('wxpay','wxpay_direct') THEN ''
            WHEN provider='alipay' AND payment_type IN ('alipay','alipay_direct') THEN ''
            WHEN provider='stripe' AND payment_type IN ('stripe','card','link','wxpay','alipay') THEN ''
            WHEN provider='airwallex' AND payment_type='airwallex' THEN ''
            ELSE 'unavailable'
        END AS issue
    FROM payments
    UNION ALL
    SELECT -c.id, (CASE WHEN c.source='transfer' THEN 'TR-' ELSE 'CR-' END)||c.id, c.created_at,
        c.paid_cents, c.bonus_cents::numeric/100,
        CASE c.source WHEN 'transfer' THEN 'CNY' WHEN 'u' THEN 'USDT' ELSE '' END,
        CASE WHEN c.source='u' THEN 'currency'
             WHEN c.source='transfer' AND c.paid_cents BETWEEN 1 AND 9007199254740991 THEN ''
             ELSE 'unavailable' END
    FROM sources_invoice_credits c
    WHERE c.user_id=$1 AND c.id>0 AND ($3::bigint[] IS NULL OR c.id=ANY($3))
), checked AS (
    SELECT s.*, l.invoice_id, l.paid_cents AS held_cents, l.order_no AS held_no,
        CASE WHEN i.status='issued' THEN 'issued'
             WHEN l.invoice_id IS NOT NULL THEN 'occupied' ELSE s.issue END AS reason
    FROM sources s
    LEFT JOIN sources_invoice_orders l ON l.order_id=s.id AND l.released_at IS NULL
    LEFT JOIN sources_invoices i ON i.id=l.invoice_id
)`

const orderPage = orderSources + `, matches AS (
    SELECT id,order_no,paid_cents,bonus,currency,reason='' AS eligible,reason,created_at FROM checked
    WHERE ($4::boolean IS NULL OR (reason='')=$4)
        AND ($5='' OR strpos(lower(order_no),lower($5))>0)
)
SELECT json_build_object('items',COALESCE(json_agg(page ORDER BY created_at DESC,id DESC),'[]'),
    'total',(SELECT count(*) FROM matches))
FROM (SELECT * FROM matches ORDER BY created_at DESC,id DESC LIMIT $6 OFFSET $7) page`

func (h *Handler) orders(c *gin.Context, uid int64) (any, error) {
	var eligible any
	switch c.Query("eligible") {
	case "":
	case "true":
		eligible = true
	case "false":
		eligible = false
	default:
		return nil, errInput
	}
	return h.page(c, orderPage, uid, nil, nil, eligible)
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
	ids     []int64
	numbers []string
	cents   []int64
	total   int64
}

// Lock both sources in a fixed order. The following separate READ COMMITTED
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
	if err := lock(`SELECT count(*) FROM (
        SELECT id FROM sources_invoice_credits WHERE user_id=$1 AND id=ANY($2)
        ORDER BY id FOR UPDATE) locked`, credits, len(b.credits)); err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, orderSources+`
        SELECT id,order_no,paid_cents FROM checked WHERE issue='' AND
            (($4::bigint=0 AND invoice_id IS NULL) OR
             (invoice_id=$4 AND held_cents=paid_cents AND held_no=order_no))`,
		uid, orders, credits, invoiceID)
	if err != nil {
		return result, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, cents int64
		var no string
		if err := rows.Scan(&id, &no, &cents); err != nil {
			return result, err
		}
		if cents <= 0 || cents > maxSafeInteger-result.total {
			return result, errUnavailable
		}
		result.ids = append(result.ids, id)
		result.numbers = append(result.numbers, no)
		result.cents = append(result.cents, cents)
		result.total += cents
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if len(result.ids) != len(b.payments)+len(b.credits) {
		return result, errUnavailable
	}
	return result, nil
}
