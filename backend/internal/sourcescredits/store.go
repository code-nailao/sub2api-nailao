package sourcescredits

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type adjustment struct {
	AdjustmentID  int64     `json:"adjustment_id"`
	CreditedCents int64     `json:"credited_cents"`
	CreatedAt     time.Time `json:"created_at"`
	Registered    bool      `json:"registered"`
	Source        *string   `json:"source,omitempty"`
	PaidCents     *int64    `json:"paid_cents,omitempty"`
	BonusCents    *int64    `json:"bonus_cents,omitempty"`
	Reference     *string   `json:"reference,omitempty"`
}

// The ledger uses decimal(20,8). Never round an adjustment to make it match
// a receipt. Both selection and registration require exact whole cents.
const eligible = `
	r.used_by = $1 AND r.type = $2 AND r.status = $3 AND r.used_at IS NOT NULL
	AND r.value > 0 AND r.value <> 'NaN'::numeric AND r.value = trunc(r.value, 2)`

func (h *Handler) recent(ctx context.Context, userID int64) ([]adjustment, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT r.id, (r.value * 100)::bigint, r.created_at,
		       c.id IS NOT NULL OR d.id IS NOT NULL,
		       c.source, COALESCE(c.paid_cents, d.principal_cents),
		       COALESCE(c.bonus_cents, d.bonus_cents), c.reference
		FROM redeem_codes r
		LEFT JOIN sources_invoice_credits c ON c.adjustment_id = r.id AND c.user_id = r.used_by
		LEFT JOIN sources_admin_deposits d ON d.adjustment_id = r.id AND d.user_id = r.used_by
		WHERE `+eligible+`
		ORDER BY r.created_at DESC, r.id DESC LIMIT 50`,
		userID, domain.AdjustmentTypeAdminBalance, domain.StatusUsed)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]adjustment, 0)
	for rows.Next() {
		var a adjustment
		if err := rows.Scan(&a.AdjustmentID, &a.CreditedCents, &a.CreatedAt, &a.Registered,
			&a.Source, &a.PaidCents, &a.BonusCents, &a.Reference); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

var (
	errMismatch  = errors.New("credit amount mismatch")
	errDuplicate = errors.New("credit already registered")
)

func (r registration) bonus(credited int64) (int64, error) {
	if r.Source == "gift" {
		return credited, nil
	}
	principal := *r.PrincipalCents
	bonus := (principal + 50) / 100
	if principal+bonus != credited {
		return 0, errMismatch
	}
	return bonus, nil
}

func (h *Handler) insert(ctx context.Context, adminID int64, r registration) (int64, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	// Keep the source row stable until commit. Unique constraints arbitrate
	// concurrent attempts, including the same reference on different rows.
	// Automatic deposits commit together with their adjustment. Once the
	// adjustment is visible this endpoint must not register it a second time.
	var credited int64
	var deposited bool
	err = tx.QueryRowContext(ctx, `
		SELECT (r.value * 100)::bigint,
		       EXISTS (SELECT 1 FROM sources_admin_deposits WHERE adjustment_id = r.id)
		FROM redeem_codes r
		WHERE `+eligible+` AND r.id = $4 FOR SHARE`,
		r.UserID, domain.AdjustmentTypeAdminBalance, domain.StatusUsed, r.AdjustmentID).Scan(&credited, &deposited)
	if err != nil {
		return 0, err
	}
	if deposited {
		return 0, errDuplicate
	}
	bonus, err := r.bonus(credited)
	if err != nil {
		return 0, err
	}

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO sources_invoice_credits
			(user_id, adjustment_id, source, paid_cents, principal_cents, bonus_cents, reference, admin_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT DO NOTHING RETURNING id`,
		r.UserID, r.AdjustmentID, r.Source, *r.PaidCents, *r.PrincipalCents, bonus, r.Reference, adminID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errDuplicate
	}
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}
