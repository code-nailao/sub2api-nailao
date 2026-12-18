package sourcesbilling

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/shopspring/decimal"
)

//go:embed history.sql
var historySQL string

type summary struct {
	Income  string `json:"income"`
	Expense string `json:"expense"`
	Net     string `json:"net"`
}

type history struct {
	response.PaginatedData
	StartDate string  `json:"start_date"`
	EndDate   string  `json:"end_date"`
	Timezone  string  `json:"timezone"`
	Summary   summary `json:"summary"`
}

func (h *Handler) read(ctx context.Context, uid int64, q query) (history, error) {
	var result history
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()

	refunds := "[]"
	if (q.kind == "" || q.kind == "refund") && q.direction != "income" {
		refunds, err = refundEvents(ctx, tx, uid, q)
		if err != nil {
			return result, err
		}
	}
	result.StartDate = q.start.Format(time.DateOnly)
	result.EndDate = q.end.AddDate(0, 0, -1).Format(time.DateOnly)
	result.Timezone = q.start.Location().String()
	result.Page, result.PageSize = q.page, q.size
	var items json.RawMessage
	err = tx.QueryRowContext(ctx, historySQL, uid, q.start, q.end, result.Timezone,
		q.kind, q.direction, refunds, q.size, int64(q.page-1)*int64(q.size), !h.simpleMode).
		Scan(&result.Total, &result.Summary.Income, &result.Summary.Expense, &result.Summary.Net, &items)
	if err != nil {
		return result, err
	}
	result.Items = items
	result.Pages = max(1, int((result.Total+int64(q.size)-1)/int64(q.size)))
	return result, tx.Commit()
}

// RefundAmount is the requested refund, not the wallet delta. A failed
// rollback retains the original debit even when a later successful retry
// records zero. Never count a pending hold or a successfully rolled back debit.
const refundSQL = `
    SELECT p.id, COALESCE(f.created_at,p.refund_at,s.created_at), COALESCE(f.detail,s.detail)
    FROM payment_orders p
    LEFT JOIN payment_audit_logs f ON f.order_id=p.id::text AND f.action='REFUND_ROLLBACK_FAILED'
    LEFT JOIN payment_audit_logs s ON s.order_id=p.id::text AND s.action='REFUND_SUCCESS'
    WHERE p.user_id=$1 AND p.order_type='balance'
      AND (f.id IS NOT NULL OR (p.status IN ('REFUNDED','PARTIALLY_REFUNDED') AND s.id IS NOT NULL))
      AND COALESCE(f.created_at,p.refund_at,s.created_at) >= $2
      AND COALESCE(f.created_at,p.refund_at,s.created_at) < $3`

type refund struct {
	ID     int64       `json:"id"`
	Posted time.Time   `json:"posted"`
	Debit  json.Number `json:"debit"`
}

// Audit detail is text, including legacy free-form entries. Decode it in Go
// so malformed text cannot abort the entire statement or spoof a field inside
// a reason. Only pass typed wallet deltas on to the aggregate.
func refundEvents(ctx context.Context, tx *sql.Tx, uid int64, q query) (string, error) {
	rows, err := tx.QueryContext(ctx, refundSQL, uid, q.start, q.end)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	events := make([]refund, 0)
	for rows.Next() {
		var r refund
		var raw []byte
		if err := rows.Scan(&r.ID, &r.Posted, &raw); err != nil {
			return "", err
		}
		var audit struct {
			Deducted json.Number `json:"balanceDeducted"`
		}
		if json.Unmarshal(raw, &audit) != nil || audit.Deducted == "" {
			continue
		}
		// Keep the original decimal representation (including scientific
		// notation) all the way to PostgreSQL. Bound it to NUMERIC(20,8).
		if len(audit.Deducted) > 64 {
			continue
		}
		n, err := decimal.NewFromString(audit.Deducted.String())
		if err != nil || !n.IsPositive() || n.Exponent() < -64 || n.Exponent() > 11 || n.GreaterThanOrEqual(decimal.New(1, 12)) {
			continue
		}
		r.Debit = audit.Deducted
		events = append(events, r)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	data, err := json.Marshal(events)
	return string(data), err
}
