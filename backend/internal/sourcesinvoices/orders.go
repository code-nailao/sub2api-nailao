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

// paymentEvidence persists the verified receipt even when an interrupted
// creation left no crypto_payment snapshot. Match it to the original binding,
// never to live provider settings. The fiat quote only verifies the payment.
// For native USDT the invoice basis is the credited principal, in CNY.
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
            AND r.evidence->>'network'=($4::jsonb->>p.payment_type)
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
    FROM payment_orders p LEFT JOIN payment_receipts r ON r.order_id=p.id
    WHERE p.user_id=$1 AND p.id>0 AND ($2::bigint[] IS NULL OR p.id=ANY($2))
), priced AS (
    SELECT payments.*, (CASE WHEN provider='bepusdt' THEN amount-bonus_amount ELSE pay_amount END)*100 AS cents
    FROM payments
), sources AS (
    SELECT id,order_no,created_at,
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
    SELECT -c.id, (CASE WHEN c.source='transfer' THEN 'TR-' ELSE 'CR-' END)||c.id, c.created_at,
        CASE WHEN c.source='u' THEN c.principal_cents ELSE c.paid_cents END, c.bonus_cents::numeric/100,
        CASE WHEN c.source IN ('transfer','u') THEN 'CNY' ELSE '' END,
        CASE WHEN EXISTS (SELECT 1 FROM sources_admin_deposits d WHERE d.adjustment_id=c.adjustment_id)
                 THEN 'unavailable'
             WHEN c.source='u' AND c.principal_cents BETWEEN 1 AND 9007199254740991 THEN ''
             WHEN c.source='transfer' AND c.paid_cents BETWEEN 1 AND 9007199254740991 THEN ''
             ELSE 'unavailable' END
    FROM sources_invoice_credits c
    WHERE c.user_id=$1 AND c.id>0 AND ($3::bigint[] IS NULL OR c.id=ANY($3))
    UNION ALL
    SELECT -d.id, 'AD-'||d.id, d.created_at, d.principal_cents, d.bonus_cents::numeric/100, 'CNY',
        CASE WHEN d.principal_cents BETWEEN 1 AND 9007199254740991
                 AND NOT EXISTS (SELECT 1 FROM sources_invoice_credits c WHERE c.adjustment_id=d.adjustment_id)
             THEN '' ELSE 'unavailable' END
    FROM sources_admin_deposits d
    WHERE d.user_id=$1 AND d.id>0 AND ($3::bigint[] IS NULL OR d.id=ANY($3))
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
    WHERE ($5::boolean IS NULL OR (reason='')=$5)
        AND ($6='' OR strpos(lower(order_no),lower($6))>0)
)
SELECT json_build_object('items',COALESCE(json_agg(page ORDER BY created_at DESC,id DESC),'[]'),
    'total',(SELECT count(*) FROM matches))
FROM (SELECT * FROM matches ORDER BY created_at DESC,id DESC LIMIT $7 OFFSET $8) page`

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
	return h.page(c, orderPage, uid, nil, nil, receiptNetworks, eligible)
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
	return b.readLines(ctx, tx, uid, invoiceID)
}

// readLines uses the same eligibility and amount rules for a preview and a claim.
// A preview is read-only. Only validate takes row locks for submission or issuance.
func (b basket) readLines(ctx context.Context, tx *sql.Tx, uid, invoiceID int64) (lines, error) {
	var result lines
	orders, credits := pq.Array(b.payments), pq.Array(b.credits)
	rows, err := tx.QueryContext(ctx, orderSources+`
        SELECT id,order_no,paid_cents FROM checked WHERE issue='' AND
            (($5::bigint=0 AND invoice_id IS NULL) OR
             (invoice_id=$5 AND held_cents=paid_cents AND held_no=order_no)) ORDER BY id`,
		uid, orders, credits, receiptNetworks, invoiceID)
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
