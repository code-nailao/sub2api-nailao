-- One row per confirmed event, before filtering and pagination. The same
-- scoped payment set identifies both credits and their generated redemptions.
WITH redemptions AS MATERIALIZED (
    SELECT id, code, type, value, used_at
    FROM redeem_codes
    WHERE used_by=$1 AND status='used' AND used_at >= $2 AND used_at < $3
      AND value<>0 AND value<>'NaN'
      AND type IN ('balance','admin_balance','invoice_fee','invoice_refund')
), payments AS MATERIALIZED (
    SELECT DISTINCT ON (NULLIF(p.recharge_code,''), CASE WHEN p.recharge_code='' THEN p.id END)
           p.id, p.recharge_code, p.amount, p.bonus_amount, p.completed_at
    FROM payment_orders p
    WHERE $5 IN ('','payment','bonus','redeem') AND $6<>'expense'
      AND p.user_id=$1 AND p.order_type='balance'
      AND ((p.completed_at >= $2 AND p.completed_at < $3) OR p.recharge_code IN (
          SELECT code FROM redemptions WHERE type='balance' AND value>0
      ))
      AND p.amount>0 AND p.amount<>'NaN'
      AND p.status IN ('COMPLETED','REFUND_REQUESTED','REFUNDING','REFUND_PENDING',
                       'PARTIALLY_REFUNDED','REFUNDED','REFUND_FAILED')
    ORDER BY NULLIF(p.recharge_code,''), CASE WHEN p.recharge_code='' THEN p.id END,
             p.completed_at NULLS LAST, p.id
), credits(key, occurred_at, kind, amount, bonus, order_id) AS (
    -- A payment uses the same wallet entry as a redemption. Keep the actual
    -- posting time and delta. A retained completed order survives code cleanup.
    SELECT 'p'||p.id, COALESCE(r.used_at,p.completed_at), 'payment', COALESCE(r.value,p.amount),
           CASE WHEN p.amount=COALESCE(r.value,p.amount) AND p.bonus_amount BETWEEN 0 AND p.amount
                THEN p.bonus_amount ELSE 0 END, p.id
    FROM payments p
    LEFT JOIN redeem_codes r ON p.recharge_code<>'' AND r.code=p.recharge_code
      AND r.used_by=$1 AND r.status='used' AND r.type='balance' AND r.value>0 AND r.value<>'NaN'
    WHERE COALESCE(r.used_at,p.completed_at) >= $2 AND COALESCE(r.used_at,p.completed_at) < $3

    UNION ALL
    -- Negative balance codes store a face value, not the amount actually
    -- deducted after the zero floor. Only admin_balance records an exact delta.
    SELECT 'r'||r.id, r.used_at, 'redeem', r.value, 0, NULL
    FROM redemptions r
    WHERE r.type='balance' AND r.value>0 AND NOT EXISTS (
        SELECT 1 FROM payments p WHERE p.recharge_code<>'' AND p.recharge_code=r.code
    )

    UNION ALL
    -- A retrospective receipt can be created much later. Attribute its bonus
    -- to the original adjustment only when the principal and bonus reconcile.
    SELECT 'a'||r.id, r.used_at, 'admin_credit', r.value,
           CASE WHEN d.id IS NOT NULL AND d.principal_cents::numeric+d.bonus_cents=r.value*100
                  THEN d.bonus_cents*0.01
                WHEN d.id IS NULL AND c.principal_cents::numeric+c.bonus_cents=r.value*100
                  THEN c.bonus_cents*0.01
                ELSE 0 END, NULL
    FROM redemptions r
    LEFT JOIN sources_admin_deposits d ON d.user_id=$1 AND d.adjustment_id=r.id
    LEFT JOIN sources_invoice_credits c ON c.user_id=$1 AND c.adjustment_id=r.id
    WHERE r.type='admin_balance' AND r.value>0

    UNION ALL
    -- Automatic deposits, unlike retrospective receipts, were posted in
    -- the adjustment transaction and retain its date if the code is purged.
    SELECT 'a'||d.adjustment_id, d.created_at, 'admin_credit',
           (d.principal_cents::numeric+d.bonus_cents)*0.01, d.bonus_cents*0.01, NULL
    FROM sources_admin_deposits d
    WHERE d.user_id=$1 AND d.created_at >= $2 AND d.created_at < $3
      AND NOT EXISTS (SELECT 1 FROM redeem_codes r WHERE r.id=d.adjustment_id)
), events(key, occurred_at, kind, amount, order_id, invoice_id, requests) AS (
    SELECT key||part.kind, occurred_at, part.kind, part.delta, order_id, NULL::bigint, NULL::bigint
    FROM credits c
    CROSS JOIN LATERAL (VALUES (c.kind,c.amount-c.bonus), ('bonus',c.bonus)) part(kind,delta)
    WHERE part.delta>0

    UNION ALL
    SELECT 'a'||id, used_at, 'deduction', value, NULL, NULL, NULL
    FROM redemptions WHERE type='admin_balance' AND value<0

    UNION ALL
    SELECT 'i'||r.id, r.used_at, r.type, r.value, NULL, link.invoice_id, NULL
    FROM redemptions r
    LEFT JOIN (
        SELECT event_id, kind, min(i.id) AS invoice_id
        FROM sources_invoices i
        CROSS JOIN LATERAL (VALUES
            (i.fee_debit_id,'invoice_fee'), (i.fee_refund_id,'invoice_refund')
        ) ids(event_id,kind)
        WHERE i.user_id=$1 AND event_id IS NOT NULL
        GROUP BY event_id, kind
    ) link ON link.event_id=r.id AND link.kind=r.type
    WHERE (r.type='invoice_fee' AND r.value<0) OR (r.type='invoice_refund' AND r.value>0)

    UNION ALL
    SELECT 'b'||id, used_at, 'bonus', bonus_amount, NULL, NULL, NULL
    FROM promo_code_usages
    WHERE user_id=$1 AND used_at >= $2 AND used_at < $3 AND bonus_amount>0 AND bonus_amount<>'NaN'

    UNION ALL
    SELECT 'f'||id, created_at, 'affiliate', amount, NULL, NULL, NULL
    FROM user_affiliate_ledger
    WHERE user_id=$1 AND action='transfer' AND created_at >= $2 AND created_at < $3
      AND amount>0 AND amount<>'NaN'

    UNION ALL
    SELECT 'x'||id, posted, 'refund', -round(debit,8), id, NULL, NULL
    FROM jsonb_to_recordset($7::jsonb) AS refunds(id bigint, posted timestamptz, debit numeric)
    WHERE round(debit,8)>0

    UNION ALL
    -- The personal side of a transfer has the opposite sign. Team spend
    -- belongs to the wallet account and never appears in personal usage.
    SELECT 't'||id, created_at, 'team_'||action, -amount, NULL, NULL, NULL
    FROM sources_team_ledger
    WHERE actor_user_id=$1 AND action<>'usage' AND created_at >= $2 AND created_at < $3
      AND $5 IN ('','team_deposit','team_withdraw')

    UNION ALL
    -- Match UsageBillingMonetaryScale per request, before summing. Do not
    -- use dashboard totals, which also include subscription usage.
    SELECT 'u'||to_char((created_at AT TIME ZONE $4)::date,'YYYY-MM-DD'),
           max(created_at), 'usage', -sum(round(actual_cost,8)), NULL, NULL, count(*)
    FROM usage_logs
    WHERE $10::boolean AND $5 IN ('','usage') AND $6<>'income'
      AND user_id=$1 AND created_at >= $2 AND created_at < $3
      AND billing_type=0 AND subscription_id IS NULL
      AND actual_cost>0 AND actual_cost<>'NaN' AND actual_cost>=0.000000005
    GROUP BY (created_at AT TIME ZONE $4)::date
), filtered AS MATERIALIZED (
    SELECT * FROM events
    WHERE ($5='' OR kind=$5)
      AND ($6='' OR ($6='income' AND amount>0) OR ($6='expense' AND amount<0))
), totals AS (
    SELECT count(*) AS total, COALESCE(sum(amount) FILTER (WHERE amount>0),0) AS income,
           COALESCE(-sum(amount) FILTER (WHERE amount<0),0) AS expense
    FROM filtered
), page AS (
    SELECT * FROM filtered ORDER BY occurred_at DESC, key COLLATE "C" LIMIT $8 OFFSET $9
)
SELECT total, trim_scale(income)::text, trim_scale(expense)::text, trim_scale(income-expense)::text,
       COALESCE((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
           'id',key, 'type',kind, 'amount',trim_scale(amount)::text, 'occurred_at',occurred_at,
           'date',to_char(occurred_at AT TIME ZONE $4,'YYYY-MM-DD'),
           'order_id',order_id, 'invoice_id',invoice_id, 'requests',requests
       )) ORDER BY occurred_at DESC, key COLLATE "C") FROM page),'[]'::jsonb)
FROM totals
