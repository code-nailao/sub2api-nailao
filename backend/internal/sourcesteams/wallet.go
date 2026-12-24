package sourcesteams

import (
	"database/sql"
	"errors"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"regexp"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/shopspring/decimal"
)

type TransferInput struct {
	Amount   decimal.Decimal `json:"amount"`
	Ref      string          `json:"ref_id"`
	Note     string          `json:"note"`
	Password string          `json:"password"`
}

type Receipt struct {
	Team     decimal.Decimal `json:"-"`
	Personal decimal.Decimal `json:"-"`
	Replay   bool            `json:"idempotent_replay"`
}

func (r Receipt) response() any {
	return map[string]any{"team_balance": r.Team.InexactFloat64(), "user_balance": r.Personal.InexactFloat64(), "idempotent_replay": r.Replay}
}

func (s *Session) unfrozen() (decimal.Decimal, decimal.Decimal, error) {
	var balance, frozen, restricted decimal.Decimal
	err := s.tx.QueryRowContext(s.ctx, `SELECT u.balance,u.frozen_balance,t.non_owner_balance FROM users u
 JOIN sources_teams t ON t.wallet_user_id=u.id WHERE t.id=$1 AND u.role='team_wallet'
 AND u.status='disabled' AND u.deleted_at IS NULL FOR UPDATE OF u`, s.team).Scan(&balance, &frozen, &restricted)
	if err == nil && !frozen.IsZero() {
		err = ErrBusy
	}
	if err == nil {
		err = s.noHolds(0)
	}
	return balance, restricted, err
}

var validRef = regexp.MustCompile(`^[[:alnum:]_-]{8,128}$`)

type ReceiptQuery struct {
	Amount decimal.Decimal `json:"amount"`
	Ref    string          `json:"ref_id"`
	Note   *string         `json:"note"`
	Action string          `json:"action"`
}

func (s *Session) Receipt(in ReceiptQuery) (any, error) {
	if !s.manager() || s.siteAdmin {
		return nil, ErrForbidden
	}
	if !validRef.MatchString(in.Ref) || !validAmount(in.Amount) || !in.Amount.IsPositive() || in.Action != "deposit" && in.Action != "withdraw" {
		return nil, ErrInvalid
	}
	if in.Action == "withdraw" {
		in.Amount = in.Amount.Neg()
	}
	r, err := s.receipt(in.Ref, in.Amount, in.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, app.NotFound("TEAM_RECEIPT_NOT_FOUND", "没有找到这笔转账的回执")
	}
	if err != nil {
		return nil, err
	}
	return r.response(), nil
}

func (s *Session) receipt(ref string, amount decimal.Decimal, note *string) (Receipt, error) {
	var r Receipt
	var previous decimal.Decimal
	var team int64
	var text string
	err := s.tx.QueryRowContext(s.ctx, `SELECT team_id,amount,note,team_balance_after,user_balance_after
 FROM sources_team_ledger WHERE actor_user_id=$1 AND ref_id=$2 AND action<>'usage'`, s.user, ref).Scan(&team, &previous, &text, &r.Team, &r.Personal)
	if err != nil {
		return r, err
	}
	if team != s.team || !previous.Equal(amount) || note != nil && *note != text {
		return r, ErrConflict
	}
	r.Replay = true
	return r, nil
}

func (s *Session) Move(in TransferInput, withdraw bool, fence func() error) (any, error) {
	if !s.manager() || s.siteAdmin || withdraw && s.role != Owner {
		return nil, ErrForbidden
	}
	if !validRef.MatchString(in.Ref) || !validText(in.Note, 500) || !in.Amount.IsPositive() || !validAmount(in.Amount) {
		return nil, ErrInvalid
	}
	if err := s.verify(in.Password); err != nil {
		return nil, err
	}
	if withdraw {
		in.Amount = in.Amount.Neg()
	}
	receipt, err := s.move(s.user, in.Amount, in.Ref, in.Note, fence)
	if err != nil {
		return nil, err
	}
	return receipt.response(), nil
}

// A positive movement transfers existing personal funds to the team. It never
// increments total_recharged or creates a payment, reward or invoice receipt.
func (s *Session) move(user int64, amount decimal.Decimal, ref, note string, fence func() error) (Receipt, error) {
	var r Receipt
	var frozen decimal.Decimal
	err := s.tx.QueryRowContext(s.ctx, `SELECT balance,frozen_balance FROM users WHERE id=$1
 AND role<>'team_wallet' AND deleted_at IS NULL FOR UPDATE`, user).Scan(&r.Personal, &frozen)
	if err != nil {
		return r, err
	}
	if user == s.user {
		if previous, e := s.receipt(ref, amount, &note); !errors.Is(e, sql.ErrNoRows) {
			return previous, e
		}
	}
	action := "deposit"
	if amount.IsNegative() {
		action = "withdraw"
		balance, restricted, err := s.unfrozen()
		if err != nil {
			return r, err
		}
		if user != s.owner || balance.Add(amount).LessThan(restricted) {
			return r, ErrFunds
		}
	} else {
		if !frozen.IsZero() {
			return r, ErrBusy
		}
		var pending bool
		err = s.tx.QueryRowContext(s.ctx, `SELECT EXISTS(SELECT 1 FROM batch_image_jobs WHERE user_id=$1 AND
 status NOT IN ('completed','failed','cancelled','output_deleted'))
 OR sources_personal_spend_busy($1)
 OR EXISTS(SELECT 1 FROM payment_orders WHERE user_id=$1 AND order_type='balance'
           AND status IN ('REFUNDING','REFUND_PENDING'))`, user).Scan(&pending)
		if err != nil {
			return r, err
		}
		if pending {
			return r, ErrBusy
		}
		// Check the committed receipt before acquiring any ephemeral fence.
		// The user row serializes admission with this entire transaction.
		if fence == nil {
			return r, ErrBusy
		}
		if err = fence(); err != nil {
			return r, err
		}
		if r.Personal.LessThan(amount) {
			return r, ErrFunds
		}
		if user != s.owner {
			if err = s.exec(`UPDATE sources_teams SET non_owner_balance=non_owner_balance+$2 WHERE id=$1`, s.team, amount); err != nil {
				return r, err
			}
		}
	}
	err = s.tx.QueryRowContext(s.ctx, `UPDATE users SET balance=balance-$2,updated_at=now() WHERE id=$1 RETURNING balance`, user, amount).Scan(&r.Personal)
	if err != nil {
		return r, err
	}
	err = s.tx.QueryRowContext(s.ctx, `UPDATE users SET balance=balance+$2,updated_at=now()
 WHERE id=$1 AND deleted_at IS NULL AND role='team_wallet' AND status='disabled' RETURNING balance`, s.wallet, amount).Scan(&r.Team)
	if err != nil {
		return r, err
	}
	s.ChangedUsers = append(s.ChangedUsers, user, s.wallet)
	err = s.exec(`INSERT INTO sources_team_ledger (team_id,actor_user_id,action,amount,ref_id,note,team_balance_after,user_balance_after)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, s.team, user, action, amount, ref, note, r.Team, r.Personal)
	return r, err
}

// Charges consume non-owner funding first, oldest deposit first. Thus the
// still-restricted part is exactly the newest suffix of non-owner deposits.
// Ownership can change only at zero, so this suffix cannot span owners.
func (s *Session) returnContributions(balance, restricted decimal.Decimal) (retErr error) {
	if balance.IsNegative() || restricted.IsNegative() || restricted.GreaterThan(balance) {
		return ErrFunds
	}
	if balance.IsZero() {
		return nil
	}
	rows, err := s.tx.QueryContext(s.ctx, `WITH deposits AS (
 SELECT actor_user_id, amount,sum(amount) OVER(ORDER BY id DESC) AS cumulative
 FROM sources_team_ledger WHERE team_id=$1 AND action='deposit' AND actor_user_id<>$2 AND $3::numeric>0
 ), payouts AS (
 SELECT actor_user_id,sum(least(amount,$3::numeric-(cumulative-amount))) AS credit FROM deposits
 WHERE cumulative-amount<$3 GROUP BY actor_user_id
 UNION ALL SELECT $2,$4::numeric-$3 WHERE $4::numeric>$3)
 SELECT actor_user_id,credit FROM payouts ORDER BY actor_user_id`, s.team, s.owner, restricted, balance)
	if err != nil {
		return err
	}
	defer dbcleanup.Close(rows, &retErr)
	type payout struct {
		user   int64
		credit decimal.Decimal
	}
	var payouts []payout
	for rows.Next() {
		var p payout
		if err = rows.Scan(&p.user, &p.credit); err != nil {
			return err
		}
		if !p.credit.IsPositive() {
			return ErrConflict
		}
		payouts = append(payouts, p)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	// Lock recipients in a deterministic order, including former members.
	// Any missing recipient rolls back the entire dissolution.
	for _, p := range payouts {
		var after decimal.Decimal
		err = s.tx.QueryRowContext(s.ctx, `UPDATE users SET balance=balance+$2,updated_at=now() WHERE id=$1 AND deleted_at IS NULL AND role<>'team_wallet' RETURNING balance`, p.user, p.credit).Scan(&after)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		ref, err := randomID()
		if err != nil {
			return err
		}
		balance = balance.Sub(p.credit)
		if err = s.exec(`INSERT INTO sources_team_ledger(team_id,actor_user_id,action,amount,ref_id,team_balance_after,user_balance_after)
 VALUES ($1,$2,'withdraw',$3,$4,$5,$6)`, s.team, p.user, p.credit.Neg(), "dissolve-"+ref, balance, after); err != nil {
			return err
		}
		s.ChangedUsers = append(s.ChangedUsers, p.user)
	}
	if !balance.IsZero() {
		return ErrConflict
	}
	if err = s.exec("UPDATE sources_teams SET non_owner_balance=0 WHERE id=$1", s.team); err != nil {
		return err
	}
	return s.exec("UPDATE users SET balance=0,updated_at=now() WHERE id=$1", s.wallet)
}
