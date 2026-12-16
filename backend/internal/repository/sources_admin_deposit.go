package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AdminDepositRepository = (*userRepository)(nil)

func (r *userRepository) AdminDepositSettings(ctx context.Context) service.SettingRepository {
	return NewSettingRepository(clientFromContext(ctx, r.client))
}

func (r *userRepository) ApplyAdminDeposit(ctx context.Context, in service.AdminDepositInput) (*service.User, bool, error) {
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return nil, false, errors.New("admin deposit requires a transaction")
	}
	client := tx.Client()
	// GetByID and RedeemCode.Create use their receiver's client directly.
	users := newUserRepositoryWithSQL(client, client)
	ref := in.CreditRef.String()
	// The HTTP record may have expired. Serialize equal references across users
	// before touching their balances, then read the committed receipt afresh.
	if _, err := client.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('admin-deposit:' || $1, 0))`, ref); err != nil {
		return nil, false, err
	}
	principal := in.TotalCents - in.BonusCents
	var matches bool
	err := scanSingleRow(ctx, client, `
		SELECT d.user_id=$2 AND d.admin_id=$3 AND d.principal_cents=$4 AND d.bonus_cents=$5
			AND (r.id IS NULL OR COALESCE(r.notes, '')=$6)
		FROM sources_admin_deposits d LEFT JOIN redeem_codes r ON r.id=d.adjustment_id
		WHERE d.credit_ref=$1`, []any{ref, in.UserID, in.AdminID, principal, in.BonusCents, in.Notes}, &matches)
	if err == nil {
		if !matches {
			return nil, false, service.ErrIdempotencyKeyConflict
		}
		user, err := users.GetByID(ctx, in.UserID)
		return user, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	code, err := service.GenerateRedeemCode()
	if err != nil {
		return nil, false, err
	}
	total := float64(in.TotalCents) / 100
	if _, err := users.AdjustBalance(ctx, in.UserID, total); err != nil {
		return nil, false, err
	}
	now := time.Now()
	adjustment := &service.RedeemCode{
		Code: code, Type: service.AdjustmentTypeAdminBalance, Value: total,
		Status: service.StatusUsed, UsedBy: &in.UserID, UsedAt: &now, Notes: in.Notes,
	}
	if err := NewRedeemCodeRepository(client).Create(ctx, adjustment); err != nil {
		return nil, false, err
	}
	if _, err := client.ExecContext(ctx, `
		INSERT INTO sources_admin_deposits (adjustment_id, user_id, admin_id, principal_cents, bonus_cents, credit_ref)
		VALUES ($1, $2, $3, $4, $5, $6)`, adjustment.ID, in.UserID, in.AdminID, principal, in.BonusCents, ref); err != nil {
		return nil, false, err
	}
	user, err := users.GetByID(ctx, in.UserID)
	return user, true, err
}
