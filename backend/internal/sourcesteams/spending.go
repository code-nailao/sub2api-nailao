package sourcesteams

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"

	"github.com/shopspring/decimal"
)

// Queryer permits a read-only check as well as admission inside the caller's transaction.
type Queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type KeyScope struct {
	TeamID, UserID, WalletUserID int64
	Available                    float64
	AvailableExact               decimal.Decimal
}

// Every writer takes the team row before checking aggregate limits. The second
// statement obtains a fresh READ COMMITTED snapshot after waiting on that lock.
// All outstanding holds consume headroom even across a calendar boundary.
const dayStart = `date_trunc('day',statement_timestamp(),'Asia/Shanghai')`
const monthStart = `date_trunc('month',statement_timestamp(),'Asia/Shanghai')`
const memberStart = `greatest(m.quota_reset_at,case m.quota_period
 when 'daily' then ` + dayStart + `
 when 'weekly' then date_trunc('week',statement_timestamp(),'Asia/Shanghai')
 when 'monthly' then ` + monthStart + ` else m.quota_reset_at end)`
const usageJoin = ` LEFT JOIN LATERAL (
 SELECT -coalesce(sum(amount) FILTER (WHERE created_at >= ` + dayStart + `),0) AS daily,
        -coalesce(sum(amount),0) AS monthly
 FROM sources_team_ledger WHERE team_id=t.id AND action='usage' AND created_at >= ` + monthStart + `
 ) spent ON true `
const memberJoin = ` LEFT JOIN LATERAL (
 SELECT -coalesce(sum(amount),0) AS consumed FROM sources_team_ledger
 WHERE team_id=m.team_id AND actor_user_id=m.user_id AND action='usage' AND created_at >= ` + memberStart + `
 ) personal ON true `

func spending(ctx context.Context, q Queryer, id int64, settlement string) (*KeyScope, decimal.Decimal, error) {
	var s KeyScope
	var available decimal.Decimal
	var eligible bool
	err := q.QueryRowContext(ctx, `SELECT t.id,m.user_id,w.id,
 least(w.balance,
 CASE WHEN t.daily_limit_usd>0 THEN t.daily_limit_usd-spent.daily-held.total END,
 CASE WHEN t.monthly_limit_usd>0 THEN t.monthly_limit_usd-spent.monthly-held.total END,
 CASE WHEN m.quota_limit>0 THEN m.quota_limit-personal.consumed-held.member END),
 (CASE WHEN $2='' THEN
  cfg.enabled AND t.status='active' AND m.status='active'
  AND NOT EXISTS (SELECT 1 FROM sources_team_holds blocked
    WHERE blocked.team_id=t.id AND blocked.user_id=m.user_id AND blocked.state='held'
     AND blocked.phase='failed' AND blocked.reason='budget_exceeded' AND blocked.evidence IS NOT NULL)
  AND u.status='active' AND u.deleted_at IS NULL
  AND a.status='active' AND a.deleted_at IS NULL AND (a.expires_at IS NULL OR a.expires_at>now())
 ELSE EXISTS (SELECT 1 FROM sources_team_holds h WHERE h.team_id=t.id AND h.user_id=m.user_id
  AND h.api_key_id=a.id AND h.state='settled' AND h.request_id=$2) END)
 AND t.deleted_at IS NULL AND w.deleted_at IS NULL AND w.role='team_wallet' AND w.status='disabled' AND a.user_id=w.id
 FROM sources_team_keys k JOIN api_keys a ON a.id=k.api_key_id
 JOIN sources_teams t ON t.id=k.team_id JOIN users w ON w.id=t.wallet_user_id
 JOIN sources_team_members m ON m.team_id=t.id AND m.user_id=k.user_id
 JOIN users u ON u.id=m.user_id JOIN sources_team_settings cfg ON cfg.id=1
 `+usageJoin+memberJoin+`
 LEFT JOIN LATERAL (SELECT coalesce(sum(amount),0) total,coalesce(sum(amount) FILTER (WHERE user_id=m.user_id),0) member
 FROM sources_team_holds WHERE team_id=t.id AND state='held') held ON true
 WHERE k.api_key_id=$1`, id, settlement).Scan(&s.TeamID, &s.UserID, &s.WalletUserID, &available, &eligible)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, decimal.Zero, nil
	}
	if err != nil {
		return nil, decimal.Zero, err
	}
	if !eligible {
		return nil, decimal.Zero, ErrForbidden
	}
	s.AvailableExact = available
	s.Available = available.InexactFloat64()
	return &s, available, nil
}

// CheckKey returns nil only for an unmapped key. The gateway also rejects an
// unmapped wallet account. Pass lock=true only inside the reservation transaction.
func CheckKey(ctx context.Context, q Queryer, keyID int64, lock bool) (*KeyScope, error) {
	if lock {
		var id int64
		err := q.QueryRowContext(ctx, `SELECT t.id FROM sources_team_settings cfg JOIN sources_teams t ON cfg.id=1
 JOIN sources_team_keys k ON k.team_id=t.id WHERE k.api_key_id=$1 FOR SHARE OF cfg FOR UPDATE OF t`, keyID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	s, _, err := spending(ctx, q, keyID, "")
	return s, err
}

// Charge runs inside the existing billing dedup transaction, after releasing
// exactly this reservation. Revocation bars new work, never an admitted bill.
func Charge(ctx context.Context, tx *sql.Tx, keyID, walletUserID int64, requestID string, cost float64) (float64, error) {
	if strings.TrimSpace(requestID) == "" || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
		return 0, ErrInvalid
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM sources_teams WHERE wallet_user_id=$1 FOR UPDATE`, walletUserID).Scan(&id); err != nil {
		return 0, err
	}
	s, available, err := spending(ctx, tx, keyID, requestID)
	if err != nil {
		return 0, err
	}
	if s == nil || s.TeamID != id || s.WalletUserID != walletUserID {
		return 0, ErrForbidden
	}
	amount := decimal.NewFromFloat(cost).Round(8)
	if amount.GreaterThan(available) {
		return 0, ErrFunds
	}
	var after decimal.Decimal
	if err = tx.QueryRowContext(ctx, `UPDATE users SET balance=balance-$2,updated_at=now()
 WHERE id=$1 AND balance>=$2 AND role='team_wallet' RETURNING balance`, walletUserID, amount).Scan(&after); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sources_teams SET non_owner_balance=greatest(non_owner_balance-$2,0) WHERE id=$1`, id, amount); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sources_team_ledger(team_id,actor_user_id,action,amount,team_balance_after,ref_id,api_key_id)
 VALUES ($1,$2,'usage',$3,$4,$5,$6)`, id, s.UserID, amount.Neg(), after, requestID, keyID)
	return after.InexactFloat64(), err
}
