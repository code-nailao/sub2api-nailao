package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type walletViewAccountsFixture struct {
	*walletAccountsFixture
	pages        [][]int64
	listFailPage int
	lookupFailID int64
	lookupError  error
}

func (r *walletViewAccountsFixture) List(_ context.Context, params pagination.PaginationParams) ([]Account, *pagination.PaginationResult, error) {
	if params.Page == r.listFailPage {
		return nil, nil, r.lookupError
	}
	var accounts []Account
	for _, id := range r.pages[params.Page-1] {
		accounts = append(accounts, *r.rows[id])
	}
	return accounts, &pagination.PaginationResult{Pages: len(r.pages)}, nil
}

func (r *walletViewAccountsFixture) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	if len(ids) > 1000 {
		return nil, errors.New("too many account IDs in one lookup")
	}
	for _, id := range ids {
		if id == r.lookupFailID {
			return nil, r.lookupError
		}
	}
	return r.walletAccountsFixture.GetByIDs(ctx, ids)
}

func walletViewFixture(t *testing.T, pages [][]int64) (*WalletManager, *walletRegistryFixture, *walletViewAccountsFixture) {
	t.Helper()
	m, repo, _, _ := managedWalletFixture(t)
	fixture, ok := m.Accounts.(*walletAccountsFixture)
	require.True(t, ok)
	accounts := &walletViewAccountsFixture{walletAccountsFixture: fixture, pages: pages}
	m.Accounts = accounts
	return m, repo, accounts
}

func TestWalletViewOnlyOffersWalletsWithSupportedChannels(t *testing.T) {
	ctx := t.Context()
	m, repo, accounts := walletViewFixture(t, [][]int64{{1, 2, 3}, {4}})
	accounts.rows[3] = &Account{ID: 3, Type: AccountTypeOAuth}
	channel := *accounts.rows[2]
	channel.ID = 4
	accounts.rows[4] = &channel
	accounts.rows[2].Status, accounts.rows[2].Schedulable = StatusDisabled, false
	shared := ManagedWallet{ID: "shared", Name: "Shared wallet", Provider: "sub", RepresentativeID: 4}
	other := ManagedWallet{ID: "other", Name: "Another wallet", Provider: "sub", RepresentativeID: 2}
	require.NoError(t, repo.Change(ctx, func(state *WalletRegistry) error {
		state.Profiles = map[string]ManagedWallet{
			shared.ID: shared,
			other.ID:  other,
			"deleted": {ID: "deleted", Name: "Deleted channel wallet"},
			"invalid": {ID: "invalid", Name: "Unsupported channel wallet"},
			"empty":   {ID: "empty", Name: "Wallet with no channels"},
		}
		state.Members = map[int64]WalletMember{
			2: {WalletID: other.ID},
			3: {WalletID: "invalid"},
			4: {WalletID: shared.ID},
			5: {WalletID: shared.ID}, // No row: a deleted channel.
			6: {WalletID: "deleted"},
		}
		return nil
	}))
	before, err := repo.Read(ctx)
	require.NoError(t, err)
	view, err := m.View(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, []ManagedWallet{other, shared}, view.Wallets)
	require.Len(t, view.Candidates, 3)
	require.Equal(t, shared.ID, view.Candidates[2].WalletID)
	after, err := repo.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestWalletViewKeepsWalletsBeyondTheCandidatePageLimitSelectable(t *testing.T) {
	ctx := t.Context()
	pages := make([][]int64, 11)
	pages[0] = []int64{1, 2}
	pages[10] = []int64{10001, 10002, 10003}
	m, repo, accounts := walletViewFixture(t, pages)
	for _, id := range pages[10] {
		channel := *accounts.rows[2]
		channel.ID = id
		accounts.rows[id] = &channel
	}
	shared := ManagedWallet{ID: "shared", Name: "Shared wallet", Provider: "sub", RepresentativeID: 10001}
	require.NoError(t, repo.Change(ctx, func(state *WalletRegistry) error {
		state.Profiles[shared.ID] = shared
		state.Profiles["deleted"] = ManagedWallet{ID: "deleted", Name: "Deleted channel wallet"}
		for id := int64(3); id <= 1003; id++ {
			state.Members[id] = WalletMember{WalletID: "deleted"}
		}
		for _, id := range []int64{10001, 10002} {
			state.Members[id] = WalletMember{WalletID: shared.ID, Identity: AccountWalletIdentity(accounts.rows[id])}
		}
		return nil
	}))

	view, err := m.View(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, []ManagedWallet{shared}, view.Wallets)
	// The drawer uses the first candidate linked to the wallet to load it.
	var selected int64
	for _, candidate := range view.Candidates {
		if candidate.WalletID == shared.ID {
			selected = candidate.ID
			break
		}
	}
	require.EqualValues(t, 10001, selected)
	wallet, err := m.View(ctx, selected)
	require.NoError(t, err)
	require.Equal(t, shared, wallet.Wallet)
	require.Len(t, wallet.Members, 2)
	require.EqualValues(t, 10001, wallet.Members[0].ID)
	require.EqualValues(t, 10002, wallet.Members[1].ID)
	require.False(t, wallet.Members[0].NeedsConfirmation)
	require.False(t, wallet.Members[1].NeedsConfirmation)
}

func TestWalletViewReturnsAccountLookupErrors(t *testing.T) {
	for _, tc := range []struct {
		name         string
		listFailPage int
		lookupFailID int64
	}{
		{name: "candidate page", listFailPage: 2},
		{name: "member beyond the candidate page limit", lookupFailID: 10001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			pages := make([][]int64, 11)
			pages[0] = []int64{1, 2}
			m, repo, accounts := walletViewFixture(t, pages)
			lookupError := errors.New("account query unavailable")
			accounts.listFailPage, accounts.lookupFailID, accounts.lookupError = tc.listFailPage, tc.lookupFailID, lookupError
			require.NoError(t, repo.Change(ctx, func(state *WalletRegistry) error {
				state.Profiles["fixture"] = ManagedWallet{ID: "fixture", Name: "Other wallet"}
				state.Members[10001] = WalletMember{WalletID: "fixture"}
				return nil
			}))
			_, err := m.View(ctx, 1)
			require.ErrorIs(t, err, lookupError)
		})
	}
}
