package service

import (
	"context"
	"errors"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

// AdminDepositInput expresses the full credit and its included gift in cents.
type AdminDepositInput struct {
	UserID     int64
	AdminID    int64
	TotalCents int64
	BonusCents int64
	CreditRef  uuid.UUID
	Notes      string
}

// Both the balance and adjustment columns are DECIMAL(20,8).
const MaxAdminDepositCents int64 = 99_999_999_999_999

type AdminDepositRepository interface {
	AdminDepositSettings(ctx context.Context) SettingRepository
	// ApplyAdminDeposit requires an active transaction. Replays return applied=false.
	ApplyAdminDeposit(context.Context, AdminDepositInput) (user *User, applied bool, err error)
}

var errAdminDepositFailed = infraerrors.InternalServer("ADMIN_DEPOSIT_FAILED", "充值未确认，请使用原充值编号重试")

func (s *adminServiceImpl) AddUserDeposit(ctx context.Context, in AdminDepositInput) (*User, error) {
	if in.UserID <= 0 || in.AdminID <= 0 || in.CreditRef == uuid.Nil ||
		in.TotalCents <= 0 || in.TotalCents > MaxAdminDepositCents || in.BonusCents < 0 || in.BonusCents > in.TotalCents {
		return nil, infraerrors.BadRequest("INVALID_ADMIN_DEPOSIT", "充值参数无效")
	}
	repo, ok := s.userRepo.(AdminDepositRepository)
	if !ok || s.entClient == nil {
		return nil, errAdminDepositFailed
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, errAdminDepositFailed
	}
	defer func() { _ = tx.Rollback() }()
	txCtx := dbent.NewTxContext(ctx, tx)
	user, applied, err := repo.ApplyAdminDeposit(txCtx, in)
	if err != nil {
		switch {
		case errors.Is(err, ErrUserNotFound), errors.Is(err, ErrIdempotencyKeyConflict), errors.Is(err, ErrBalanceNegative):
			return nil, err
		default:
			return nil, errAdminDepositFailed
		}
	}
	if !applied {
		return user, nil
	}

	// AccrueQuota joins the Ent transaction. A failed commit must also undo the rebate.
	principal := in.TotalCents - in.BonusCents
	if principal > 0 && s.settingService != nil && s.affiliateService != nil {
		settings := NewSettingService(repo.AdminDepositSettings(txCtx), s.cfg)
		if settings.IsAffiliateAdminRechargeEnabled(txCtx) {
			if err := s.accrueDepositRebate(txCtx, settings, in.UserID, principal); err != nil {
				return nil, errAdminDepositFailed
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errAdminDepositFailed
	}
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, in.UserID)
	}
	s.invalidateAdminBalanceCache(in.UserID)
	return user, nil
}

// Bind all settings reads to the same connection. Waiting for a second
// connection while holding the user's balance lock can exhaust a small pool.
func (s *adminServiceImpl) accrueDepositRebate(ctx context.Context, settings *SettingService, userID, principal int64) error {
	accrual := s.affiliateService
	if base, ok := accrual.(*AffiliateService); ok && base != nil {
		scoped := *base
		scoped.settingService = settings
		accrual = &scoped
	}
	_, err := accrual.AccrueInviteRebate(ctx, userID, float64(principal)/100)
	return err
}
