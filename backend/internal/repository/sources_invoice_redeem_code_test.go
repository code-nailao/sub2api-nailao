package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestInvoiceEntriesBalanceHistory(t *testing.T) {
	ctx := t.Context()
	_, client := newUserEntRepo(t)
	repo := NewRedeemCodeRepository(client)
	user := client.User.Create().SetEmail("synthetic").SetPasswordHash("placeholder").SaveX(ctx)
	now := time.Now()
	deltas := map[string]float64{"invoice_fee": -1, "invoice_refund": 1}
	for _, kind := range []string{"invoice_fee", "invoice_refund"} {
		delta := deltas[kind]
		client.RedeemCode.Create().SetCode(kind).SetType(kind).SetValue(delta).
			SetStatus(service.StatusUsed).SetUsedBy(user.ID).SetUsedAt(now).SetNotes("#7").SaveX(ctx)
	}
	other := client.User.Create().SetEmail("other").SetPasswordHash("placeholder").SaveX(ctx)
	client.RedeemCode.Create().SetCode("other").SetType("invoice_fee").SetValue(-1).
		SetStatus(service.StatusUsed).SetUsedBy(other.ID).SetUsedAt(now).SetNotes("#8").SaveX(ctx)

	recent, err := repo.ListByUser(ctx, user.ID, 0)
	require.NoError(t, err)
	require.Len(t, recent, 2)
	require.Equal(t, "invoice_refund", recent[0].Type)
	require.Equal(t, "invoice_fee", recent[1].Type)
	params := pagination.DefaultPagination()
	history, page, err := repo.ListByUserPaginated(ctx, user.ID, params, "")
	require.NoError(t, err)
	require.Equal(t, int64(2), page.Total)
	require.Equal(t, recent, history)
	for _, entry := range history {
		filtered, page, err := repo.ListByUserPaginated(ctx, user.ID, params, entry.Type)
		require.NoError(t, err)
		require.Equal(t, int64(1), page.Total)
		require.Equal(t, []service.RedeemCode{entry}, filtered)
		require.Equal(t, deltas[entry.Type], entry.Value)
		require.Equal(t, "#7", entry.Notes)
	}

	total, err := repo.SumPositiveBalanceByUser(ctx, user.ID)
	require.NoError(t, err)
	require.Zero(t, total)
	for _, kind := range []string{service.RedeemTypeBalance, service.AdjustmentTypeAdminBalance} {
		client.RedeemCode.Create().SetCode(kind).SetType(kind).SetValue(1).
			SetStatus(service.StatusUsed).SetUsedBy(user.ID).SetUsedAt(now).SaveX(ctx)
	}
	total, err = repo.SumPositiveBalanceByUser(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, float64(2), total)
}

func TestInvoiceEntriesRedeemManagement(t *testing.T) {
	ctx := t.Context()
	_, client := newUserEntRepo(t)
	repo := NewRedeemCodeRepository(client)
	ordinary := client.RedeemCode.Create().SetCode("ordinary").SetStatus(service.StatusUsed).SetNotes("original").SaveX(ctx)
	params := pagination.PaginationParams{Page: 1, PageSize: 1}
	for _, kind := range []string{"invoice_fee", "invoice_refund"} {
		entry := client.RedeemCode.Create().SetCode(kind).SetType(kind).
			SetStatus(service.StatusUsed).SetNotes("#7").SaveX(ctx)

		// Management and CSV share the same filtered query and count.
		codes, page, err := repo.ListWithFilters(ctx, params, "", service.StatusUsed, "")
		require.NoError(t, err)
		require.Equal(t, int64(1), page.Total)
		require.Len(t, codes, 1)
		require.Equal(t, ordinary.ID, codes[0].ID)
		codes, page, err = repo.ListWithFilters(ctx, params, kind, "", entry.Code)
		require.NoError(t, err)
		require.Zero(t, page.Total)
		require.Empty(t, codes)
		_, err = repo.GetByID(ctx, entry.ID)
		require.ErrorIs(t, err, service.ErrRedeemCodeNotFound)
		_, err = repo.GetByCode(ctx, entry.Code)
		require.ErrorIs(t, err, service.ErrRedeemCodeNotFound)

		notes, unused := "edited", service.StatusUnused
		for _, fields := range []service.RedeemCodeBatchUpdateFields{{Notes: &notes}, {Status: &unused}} {
			n, err := repo.BatchUpdate(ctx, []int64{ordinary.ID, entry.ID}, fields)
			require.ErrorIs(t, err, service.ErrRedeemCodeNotFound)
			require.Zero(t, n)
		}
		code := redeemCodeEntityToService(entry)
		code.Status = service.StatusExpired
		require.ErrorIs(t, repo.Update(ctx, code), service.ErrRedeemCodeNotFound)
		code.Status = service.StatusUnused
		code.Type = service.RedeemTypeBalance
		require.ErrorIs(t, repo.Update(ctx, code), service.ErrRedeemCodeNotFound)
		require.ErrorIs(t, repo.Delete(ctx, entry.ID), service.ErrRedeemCodeNotFound)
		got := client.RedeemCode.GetX(ctx, entry.ID)
		require.Equal(t, kind, got.Type)
		require.Equal(t, service.StatusUsed, got.Status)
		require.Equal(t, "#7", *got.Notes)
	}

	// A rejected mixed batch leaves ordinary notes untouched and editable.
	got, err := repo.GetByCode(ctx, ordinary.Code)
	require.NoError(t, err)
	require.Equal(t, "original", got.Notes)
	notes := "edited"
	n, err := repo.BatchUpdate(ctx, []int64{ordinary.ID}, service.RedeemCodeBatchUpdateFields{Notes: &notes})
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	require.Equal(t, notes, *client.RedeemCode.GetX(ctx, ordinary.ID).Notes)
	require.NoError(t, repo.Delete(ctx, ordinary.ID))
	require.NoError(t, repo.Delete(ctx, ordinary.ID))
}

func TestInvoiceEntriesCannotBeRedeemedEvenIfUnused(t *testing.T) {
	ctx := t.Context()
	_, client := newUserEntRepo(t)
	repo := NewRedeemCodeRepository(client)
	user := client.User.Create().SetEmail("synthetic").SetPasswordHash("placeholder").SaveX(ctx)
	for _, kind := range []string{"invoice_fee", "invoice_refund"} {
		entry := client.RedeemCode.Create().SetCode(kind).SetType(kind).SetStatus(service.StatusUnused).SaveX(ctx)
		require.False(t, redeemCodeEntityToService(entry).CanUse())
		require.ErrorIs(t, repo.Use(ctx, entry.ID, user.ID), service.ErrRedeemCodeUsed)
		require.Nil(t, client.RedeemCode.GetX(ctx, entry.ID).UsedBy)
	}
	ordinary := client.RedeemCode.Create().SetCode("ordinary").SetType(service.RedeemTypeBalance).SaveX(ctx)
	require.True(t, redeemCodeEntityToService(ordinary).CanUse())
	require.NoError(t, repo.Use(ctx, ordinary.ID, user.ID))
}
