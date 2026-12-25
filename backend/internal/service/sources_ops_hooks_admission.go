package service

import (
	"context"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

func (s *adminServiceImpl) persistAccountWithAutomationAdmission(ctx context.Context, account *Account, groupIDs []int64, persist func(context.Context) error) error {
	operations := s.operations
	if operations == nil || operations.db == nil {
		return persist(ctx)
	}
	approved, err := operations.AutomationAdmissionForAccountCreate(ctx, account, groupIDs)
	if err != nil {
		return err
	}
	if approved == nil {
		return persist(ctx)
	}

	tx := dbent.TxFromContext(ctx)
	ownsTx := tx == nil
	if ownsTx {
		if s.entClient == nil {
			return errAutomationUnavailable
		}
		tx, err = s.entClient.Tx(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		ctx = dbent.NewTxContext(ctx, tx)
	}
	account.Schedulable = false
	if err = persist(ctx); err != nil {
		return err
	}
	// CreateAccount has no authenticated human actor ID in its service input.
	if err = operations.RegisterAutomationAdmission(ctx, account.ID, 0, *approved, operations.RegisterOperationalAdmissionOwner); err != nil {
		return err
	}
	if ownsTx {
		return tx.Commit()
	}
	return nil
}
