package sourcesteams

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/shopspring/decimal"
)

// HoldCost verifies the immutable pricing receipt, digest and complete
// ownership tuple in the billing repository. Clients supply no bill data.
type HoldCost func([]byte, int64, int64, int64, int64, string, string) (float64, error)

// A narrowly scoped exception to the no-active-holds rule. Only an increase
// that covers all confirmed receipts blocked by this cumulative cap can pass.
// A reset, period change or a live/unknown reservation must still fail closed.
func (s *Session) allowCapIncrease(user int64, role string, in MemberInput, verify HoldCost) (retErr error) {
	if verify == nil || in.Quota == nil || !in.Quota.IsPositive() || in.Status != nil ||
		in.Role != nil && *in.Role != role || in.Period != nil && *in.Period != "none" {
		return ErrBusy
	}

	// Team and membership rows are already locked. Only include funds that
	// become available by capturing these exact holds. Other holds count in full.
	var previous, used, capacity decimal.Decimal
	var cumulative bool
	err := s.tx.QueryRowContext(s.ctx, `SELECT m.quota_limit,m.quota_period='none',personal.consumed,
 least(w.balance+held.member,
 CASE WHEN t.daily_limit_usd>0 THEN t.daily_limit_usd-spent.daily-held.others END,
 CASE WHEN t.monthly_limit_usd>0 THEN t.monthly_limit_usd-spent.monthly-held.others END)
 FROM sources_teams t JOIN sources_team_members m ON m.team_id=t.id
 JOIN users w ON w.id=t.wallet_user_id
 `+usageJoin+memberJoin+`
 LEFT JOIN LATERAL (SELECT coalesce(sum(amount) FILTER (WHERE user_id=m.user_id),0) member,
 coalesce(sum(amount) FILTER(WHERE user_id<>m.user_id),0) others FROM sources_team_holds
 WHERE team_id=t.id AND state='held') held ON true
 WHERE t.id=$1 AND m.user_id=$2 AND w.role='team_wallet' AND w.deleted_at IS NULL`, s.team, user).Scan(&previous, &cumulative, &used, &capacity)
	if err != nil {
		return err
	}
	if !cumulative || !previous.IsPositive() || !in.Quota.GreaterThan(previous) {
		return ErrBusy
	}

	rows, err := s.tx.QueryContext(s.ctx, `SELECT h.id,h.api_key_id,h.request_id,h.evidence,
 coalesce(h.phase='failed' AND h.reason='budget_exceeded' AND h.evidence IS NOT NULL
 AND k.user_id=h.user_id AND k.team_id=h.team_id AND a.user_id=$3,false),
 a.quota,a.quota_used
 FROM sources_team_holds h LEFT JOIN sources_team_keys k ON k.api_key_id=h.api_key_id
 LEFT JOIN api_keys a ON a.id=h.api_key_id
 WHERE h.team_id=$1 AND h.user_id=$2 AND h.state='held' ORDER BY h.id FOR UPDATE OF h`, s.team, user, s.wallet)
	if err != nil {
		return err
	}
	defer dbcleanup.Close(rows, &retErr)
	var ids []string
	var total decimal.Decimal
	byKey := map[int64]decimal.Decimal{}
	for rows.Next() {
		var hold, request string
		var key int64
		var evidence []byte
		var finished bool
		var cap, charged decimal.Decimal
		if err = rows.Scan(&hold, &key, &request, &evidence, &finished, &cap, &charged); err != nil {
			return err
		}
		if !finished {
			return ErrBusy
		}
		original, err := verify(evidence, s.team, s.wallet, user, key, hold, request)
		if err != nil || original <= 0 {
			return ErrBusy
		}
		cost := decimal.NewFromFloat(original).Round(8)
		byKey[key] = byKey[key].Add(cost)
		if cap.IsPositive() && charged.Add(byKey[key]).GreaterThan(cap) {
			return ErrBusy
		}
		total = total.Add(cost)
		ids = append(ids, hold)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	required := used.Add(total)
	if len(ids) == 0 || !required.GreaterThan(previous) || required.GreaterThan(*in.Quota) || total.GreaterThan(capacity) {
		return ErrBusy
	}
	for _, id := range ids {
		if err = s.exec(`INSERT INTO sources_team_hold_events(hold_id,phase,reason,actor_user_id)
 VALUES ($1,'failed','member_cap_increased',$2)`, id, s.user); err != nil {
			return err
		}
	}
	return nil
}
