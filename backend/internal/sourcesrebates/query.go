package sourcesrebates

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type record struct {
	CreatedAt       time.Time  `json:"created_at"`
	Amount          string     `json:"amount"`
	SourceType      string     `json:"source_type"`
	Status          string     `json:"status"`
	FrozenUntil     *time.Time `json:"frozen_until,omitempty"`
	InviteeEmail    string     `json:"invitee_email,omitempty"`
	InviteeUsername string     `json:"invitee_username,omitempty"`
}

// Only accruals have a per-invitee attribution. No order link does not tell
// us whether a credit came from redemption, manual recharge or a legacy order.
// Count and page share a snapshot, including when the requested page is empty.
const recordsSQL = `
WITH entries AS (
    SELECT l.id, l.created_at, l.amount, a.user_id AS invitee_id,
           CASE WHEN l.action <> 'accrue' THEN l.action
                WHEN l.source_order_id IS NOT NULL THEN 'order'
                ELSE 'unknown' END AS source_type,
           CASE WHEN l.action = 'transfer' THEN 'transferred'
                WHEN l.action = 'withdraw' THEN 'withdrawn'
                WHEN l.frozen_until > NOW() THEN 'frozen'
                ELSE 'credited' END AS status,
           CASE WHEN l.action = 'accrue' AND l.frozen_until > NOW()
                THEN l.frozen_until END AS frozen_until
    FROM user_affiliate_ledger l
    LEFT JOIN user_affiliates a ON l.action = 'accrue'
        AND a.user_id = l.source_user_id AND a.inviter_id = l.user_id
    WHERE l.user_id = $1 AND l.action IN ('accrue', 'transfer', 'withdraw')
      AND ($2::bigint IS NULL OR a.user_id = $2)
      AND ($3::timestamptz IS NULL OR l.created_at >= $3)
      AND ($4::timestamptz IS NULL OR l.created_at < $4)
), filtered AS (
    SELECT * FROM entries
    WHERE ($5 = '' OR status = $5) AND ($6 = '' OR source_type = $6)
), page AS (
    SELECT * FROM filtered ORDER BY created_at DESC, id DESC LIMIT $7 OFFSET $8
)
SELECT totals.n, p.created_at, COALESCE(p.amount::text, ''), COALESCE(p.source_type, ''),
       COALESCE(p.status, ''), p.frozen_until, COALESCE(u.email, ''), COALESCE(u.username, '')
FROM (SELECT COUNT(*) AS n FROM filtered) totals
LEFT JOIN page p ON TRUE
LEFT JOIN users u ON u.id = p.invitee_id AND u.deleted_at IS NULL
ORDER BY p.created_at DESC, p.id DESC`

func (h *Handler) records(ctx context.Context, owner int64, f filter, size, offset int) ([]record, int64, error) {
	rows, err := h.db.QueryContext(ctx, recordsSQL, owner, f.inviteeID, f.start, f.end, f.status, f.sourceType, size, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]record, 0, size)
	var total int64
	for rows.Next() {
		var item record
		var createdAt *time.Time
		var email, username string
		if err := rows.Scan(&total, &createdAt, &item.Amount, &item.SourceType, &item.Status,
			&item.FrozenUntil, &email, &username); err != nil {
			return nil, 0, err
		}
		if createdAt == nil {
			continue
		}
		item.CreatedAt = *createdAt
		item.InviteeEmail, item.InviteeUsername = service.MaskAffiliateInvitee(email, username)
		items = append(items, item)
	}
	return items, total, rows.Err()
}
