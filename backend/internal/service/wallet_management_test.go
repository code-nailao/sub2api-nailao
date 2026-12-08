package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type walletRegistryFixture struct {
	mu    sync.Mutex
	state WalletRegistry
}

func (r *walletRegistryFixture) Read(context.Context) (WalletRegistry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := json.Marshal(r.state)
	var copy WalletRegistry
	_ = json.Unmarshal(raw, &copy)
	copy.Initialize()
	return copy, nil
}
func (r *walletRegistryFixture) Change(ctx context.Context, f func(*WalletRegistry) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := json.Marshal(r.state)
	var copy WalletRegistry
	_ = json.Unmarshal(raw, &copy)
	copy.Initialize()
	if err := f(&copy); err != nil {
		return err
	}
	r.state = copy
	return nil
}

func (r *walletRegistryFixture) ChangeMetadata(ctx context.Context, f func(*WalletRegistry) error) error {
	return r.Change(ctx, f)
}

type walletAccountsFixture struct {
	AccountRepository
	rows map[int64]*Account
}

func (r *walletAccountsFixture) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	rows := []*Account{}
	for _, id := range ids {
		if a := r.rows[id]; a != nil {
			rows = append(rows, a)
		}
	}
	return rows, nil
}
func (r *walletAccountsFixture) List(context.Context, pagination.PaginationParams) ([]Account, *pagination.PaginationResult, error) {
	rows := []Account{}
	for _, a := range r.rows {
		rows = append(rows, *a)
	}
	return rows, &pagination.PaginationResult{Pages: 1}, nil
}

type walletMailFixture struct {
	calls int
	err   error
}

func (m *walletMailFixture) SendEmail(context.Context, string, string, string) error {
	m.calls++
	return m.err
}

func managedWalletFixture(t *testing.T) (*WalletManager, *walletRegistryFixture, *walletSnapshotFixture, *walletMailFixture) {
	t.Helper()
	reader, a := walletFixture(nil)
	t.Cleanup(reader.Stop)
	b := *a
	b.ID = 2
	b.Name = "Second channel"
	b.Credentials = map[string]any{"api_key": "different-key", "base_url": "https://same-supplier.example"}
	a.Name = "First channel"
	accounts := &walletAccountsFixture{rows: map[int64]*Account{1: a, 2: &b}}
	now := time.Now().UTC()
	snapshot := &walletSnapshotFixture{row: &AccountWalletSnapshot{AccountID: 1, Identity: AccountWalletIdentity(a), Value: AccountWallet{Status: "ready", Remaining: "50", Unit: "USD", CheckedAt: &now, LastAttemptAt: &now, AutoRefresh: true}}}
	state := WalletRegistry{Version: 1, PortalImported: true, PortalSeenAt: now}
	state.Initialize()
	repo := &walletRegistryFixture{state: state}
	mail := &walletMailFixture{}
	manager := &WalletManager{Repo: repo, Reader: reader, Accounts: accounts, Mail: mail, IdentitySecret: "01234567890123456789012345678901"}
	reader.store, reader.accounts, reader.Manager = snapshot, accounts, manager
	return manager, repo, snapshot, mail
}

func TestWalletSharedMembershipRequiresConfirmationAndKeepsIdentities(t *testing.T) {
	m, repo, _, _ := managedWalletFixture(t)
	ctx := context.Background()
	input := WalletSettingsInput{Name: "Shared supplier", Provider: "sub", RepresentativeID: 1, Members: []int64{1, 2}, Alert: WalletAlertRule{Recipients: []string{}}}
	_, err := m.Save(ctx, 1, 9, input)
	require.Error(t, err)
	input.ConfirmShared = true
	wallet, err := m.Save(ctx, 1, 9, input)
	require.NoError(t, err)
	accounts, ok := m.Accounts.(*walletAccountsFixture)
	require.True(t, ok)
	a := accounts.rows[2]
	value := m.Reader.Read(ctx, a, false)
	require.Equal(t, "50", value.Remaining)
	require.Equal(t, 2, value.SharedCount)
	require.Equal(t, wallet.ID, value.WalletID)
	require.False(t, m.IsQueryChannel(ctx, a))
	require.True(t, m.IsQueryChannel(ctx, accounts.rows[1]))
	a.Credentials = map[string]any{"api_key": "rotated", "base_url": "https://same-supplier.example"}
	value = m.Reader.Read(ctx, a, false)
	require.Equal(t, "rebind_required", value.Status)
	require.Empty(t, value.Remaining)
	state, _ := repo.Read(ctx)
	require.Len(t, state.Profiles, 1)
	require.False(t, state.Profiles[wallet.ID].Alert.Enabled)
	input.ID, input.Revision = wallet.ID, 0
	_, err = m.Save(ctx, 1, 9, input)
	require.ErrorIs(t, err, ErrWalletRegistryConflict)
}

func TestWalletRenameProfileChangesOnlyMetadata(t *testing.T) {
	ctx := context.Background()
	stamp := time.Now().UTC().Add(-time.Hour)
	profile := ManagedWallet{ID: "sub:fixture", Revision: 4, Name: "Old name", Provider: "sub", RepresentativeID: 1,
		Alert: WalletAlertRule{Enabled: true, Threshold: "10", Unit: "USD"}, Alarm: WalletAlarm{Low: true, Episode: "fixture"}, UpdatedBy: 1, UpdatedAt: stamp}
	repo := &walletRegistryFixture{state: WalletRegistry{
		Profiles: map[string]ManagedWallet{profile.ID: profile},
		// There is no live account repository and no ready bridge.
		Members:      map[int64]WalletMember{1: {WalletID: profile.ID, Identity: "historic", Revision: 2}},
		Deliveries:   map[string]WalletDelivery{"pending": {WalletID: profile.ID, WalletRevision: profile.Revision, Status: "pending"}},
		DisplayNames: map[string]WalletDisplayName{profile.ID: {Name: "Overview alias"}},
	}}
	m := &WalletManager{Repo: repo}
	before, err := repo.Read(ctx)
	require.NoError(t, err)
	name, err := m.RenameProfile(ctx, profile.ID, "  Configured name  ", profile.Name, 2)
	require.NoError(t, err)
	require.Equal(t, "Configured name", name)
	after, err := repo.Read(ctx)
	require.NoError(t, err)
	updated := after.Profiles[profile.ID]
	require.Equal(t, name, updated.Name)
	require.EqualValues(t, 2, updated.UpdatedBy)
	require.True(t, updated.UpdatedAt.After(stamp))
	before.Profiles[profile.ID] = ManagedWallet{ID: profile.ID, Revision: profile.Revision, Name: name,
		Provider: profile.Provider, RepresentativeID: profile.RepresentativeID, Alert: profile.Alert, Alarm: profile.Alarm, UpdatedBy: 2, UpdatedAt: updated.UpdatedAt}
	require.Equal(t, before, after, "no other registry state should change")

	_, err = m.RenameProfile(ctx, profile.ID, "Concurrent name", profile.Name, 3)
	require.ErrorIs(t, err, ErrWalletRegistryConflict)
	_, err = m.RenameProfile(ctx, "sub:missing", "New name", "", 3)
	require.ErrorIs(t, err, ErrWalletProfileNotFound)
	_, err = m.RenameProfile(ctx, profile.ID, strings.Repeat("名", 161), name, 3)
	require.ErrorIs(t, err, ErrWalletSetup)
	_, err = m.RenameProfile(ctx, profile.ID, name, name, 3)
	require.NoError(t, err)
	unchanged, err := repo.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, after, unchanged, "failed requests and a no-op must not change the wallet")
}

func TestWalletSaveDoesNotOverwriteConcurrentProfileName(t *testing.T) {
	m, _, _, _ := managedWalletFixture(t)
	ctx := context.Background()
	input := WalletSettingsInput{Name: "Configured wallet", Provider: "sub", RepresentativeID: 1, Members: []int64{1}}
	wallet, err := m.Save(ctx, 1, 9, input)
	require.NoError(t, err)
	input.ID, input.Revision = wallet.ID, wallet.Revision

	originalName := input.Name
	name, err := m.RenameProfile(ctx, wallet.ID, "Maintenance name", originalName, 8)
	require.NoError(t, err)

	// Both an older browser and a modern, stale drawer must reload.
	_, err = m.Save(ctx, 1, 9, input)
	require.ErrorIs(t, err, ErrWalletRegistryConflict)
	input.ExpectedName = &originalName
	_, err = m.Save(ctx, 1, 9, input)
	require.ErrorIs(t, err, ErrWalletRegistryConflict)
	input.Name = name
	_, err = m.Save(ctx, 1, 9, input)
	require.ErrorIs(t, err, ErrWalletRegistryConflict, "even a matching submission cannot waive a stale explicit expected_name")

	// An old client can still save unrelated settings with the current name.
	input.ExpectedName = nil
	updated, err := m.Save(ctx, 1, 9, input)
	require.NoError(t, err)
	require.Equal(t, name, updated.Name)
	input.ExpectedName = &name
	input.Revision, input.Name = updated.Revision, "Edited in drawer"
	updated, err = m.Save(ctx, 1, 9, input)
	require.NoError(t, err)
	require.Equal(t, input.Name, updated.Name)
}

func TestWalletSavePreservesLegacyMultibyteName(t *testing.T) {
	m, repo, _, _ := managedWalletFixture(t)
	ctx := context.Background()
	input := WalletSettingsInput{Name: "Configured wallet", Provider: "sub", RepresentativeID: 1, Members: []int64{1}}
	wallet, err := m.Save(ctx, 1, 9, input)
	require.NoError(t, err)

	// The old overview rename could store 160 Unicode characters in the profile.
	name := strings.Repeat("钱包", 80)
	require.NoError(t, repo.Change(ctx, func(state *WalletRegistry) error {
		wallet.Name = name
		state.Profiles[wallet.ID] = wallet
		return nil
	}))
	view, err := m.View(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, name, view.Wallet.Name)

	input.ID, input.Revision, input.Name = view.Wallet.ID, view.Wallet.Revision, view.Wallet.Name
	input.Alert.RepeatHours = 6
	saved, err := m.Save(ctx, 1, 9, input)
	require.NoError(t, err)
	require.Equal(t, name, saved.Name)
	require.Equal(t, 6, saved.Alert.RepeatHours)

	input.Revision = saved.Revision
	for _, invalid := range []string{name + "名", string([]byte{0xff})} {
		input.Name = invalid
		_, err = m.Save(ctx, 1, 9, input)
		require.ErrorIs(t, err, ErrWalletSetup)
	}
	state, err := repo.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, name, state.Profiles[saved.ID].Name)
	require.Equal(t, saved.Revision, state.Profiles[saved.ID].Revision)
}

func TestWalletAlertsPersistOneEpisodeAndRequireTwoSuccessesToRecover(t *testing.T) {
	m, repo, snap, mail := managedWalletFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	wallet, err := m.Save(ctx, 1, 9, WalletSettingsInput{Name: "Shared supplier", Provider: "sub", RepresentativeID: 1, Members: []int64{1}, Alert: WalletAlertRule{Enabled: true, Threshold: "100", Unit: "USD", Recipients: []string{"owner@example.invalid"}, NotifyRecovery: true}})
	require.NoError(t, err)
	// Enabling does not alert from the sample which existed before saving.
	m.Tick(ctx)
	require.Zero(t, mail.calls)
	newTime := now.Add(time.Millisecond)
	snap.row.Value.CheckedAt = &newTime
	snap.row.Value.LastAttemptAt = &newTime
	m.Tick(ctx)
	m.Tick(ctx)
	require.Equal(t, 1, mail.calls)
	state, _ := repo.Read(ctx)
	require.Len(t, state.Deliveries, 1)
	require.True(t, state.Profiles[wallet.ID].Alarm.Low)
	observe := func(amount string, success bool, minute int) {
		at := now.Add(time.Duration(minute) * time.Minute)
		value := AccountWallet{Status: "ready", Remaining: amount, Unit: "USD", CheckedAt: &at, LastAttemptAt: &at}
		if !success {
			value.Status = "error"
		}
		require.NoError(t, m.observe(ctx, wallet, walletObservation{Value: value, Names: []string{"First channel"}, Valid: true}, []string{"owner@example.invalid"}, at))
	}
	observe("150", true, 1)
	state, _ = repo.Read(ctx)
	require.True(t, state.Profiles[wallet.ID].Alarm.Low)
	observe("150", false, 2)
	observe("150", true, 3)
	state, _ = repo.Read(ctx)
	require.True(t, state.Profiles[wallet.ID].Alarm.Low)
	observe("150", true, 4)
	state, _ = repo.Read(ctx)
	require.False(t, state.Profiles[wallet.ID].Alarm.Low)
	require.Len(t, state.Deliveries, 2)
	observe("0", true, 5)
	state, _ = repo.Read(ctx)
	require.True(t, state.Profiles[wallet.ID].Alarm.Low)
	require.Len(t, state.Deliveries, 3)
}

func TestWalletMailUnknownOutcomeDoesNotRetry(t *testing.T) {
	m, repo, snap, mail := managedWalletFixture(t)
	ctx := context.Background()
	_, err := m.Save(ctx, 1, 9, WalletSettingsInput{Name: "<script>bad</script>", Provider: "sub", RepresentativeID: 1, Members: []int64{1}, Alert: WalletAlertRule{Enabled: true, Threshold: "100", Unit: "USD", Recipients: []string{"owner@example.invalid"}}})
	require.NoError(t, err)
	at := time.Now().UTC().Add(time.Millisecond)
	snap.row.Value.CheckedAt = &at
	snap.row.Value.LastAttemptAt = &at
	mail.err = errors.New("close writer: connection lost")
	m.Tick(ctx)
	m.Tick(ctx)
	require.Equal(t, 1, mail.calls)
	state, _ := repo.Read(ctx)
	for _, d := range state.Deliveries {
		require.Equal(t, "uncertain", d.Status)
		require.NotContains(t, d.HTML, "<script>")
	}
}

func TestWalletBridgeImportsExistingNewLinksOnlyOnce(t *testing.T) {
	m, repo, _, _ := managedWalletFixture(t)
	repo.state.PortalImported = false
	accounts, ok := m.Accounts.(*walletAccountsFixture)
	require.True(t, ok)
	a := accounts.rows[1]
	var input PortalWalletSync
	require.NoError(t, json.Unmarshal([]byte(`{"sources":[{"id":"source1","name":"Existing","origin":"https://new.example","account_id":42,"revision":3,"status":"ok","last_balance":{"account_id":42,"remaining":"80","unit":"USD","checked_at":"2026-10-25T00:00:00Z"}}],"bindings":[{"account_id":1,"source_id":"source1","revision":7}]}`), &input))
	input.GeneratedAt = time.Now().UTC()
	input.Bindings[0].Marker = SourcesBalanceMarker(a, m.IdentitySecret)
	require.NoError(t, m.SyncPortal(context.Background(), input))
	state, _ := repo.Read(context.Background())
	require.Equal(t, "new:source1", state.Members[1].WalletID)
	require.False(t, state.Profiles["new:source1"].Alert.Enabled)
	require.NoError(t, m.BindSource(context.Background(), 1, "", 0, 7, 9))
	input.GeneratedAt = input.GeneratedAt.Add(time.Millisecond)
	require.NoError(t, m.SyncPortal(context.Background(), input))
	state, _ = repo.Read(context.Background())
	require.Empty(t, state.Members[1].WalletID, "legacy file must not resurrect an unlinked membership")
}

type portalWalletSamplesFixture struct {
	AccountWalletSamplesRepository
	byAccount map[int64][]WalletBalanceSample
}

func (s *portalWalletSamplesFixture) Record(_ context.Context, sample WalletBalanceSample) error {
	s.byAccount[sample.AccountID] = append(s.byAccount[sample.AccountID], sample)
	return nil
}

func TestWalletPortalHistoryTracksCanonicalChannelAndSource(t *testing.T) {
	ctx := context.Background()
	m, repo, _, _ := managedWalletFixture(t)
	repo.state.PortalImported = false
	accounts, ok := m.Accounts.(*walletAccountsFixture)
	require.True(t, ok)
	account := accounts.rows[1]
	samples := &portalWalletSamplesFixture{byAccount: map[int64][]WalletBalanceSample{}}
	m.Samples = samples
	source := deletionSourceFixture(t)
	source.LastBalance.Unit = "CNY"
	source.BalanceConversionID = strings.Repeat("a", 64)
	other := deletionSourceFixture(t)
	other.ID = "source2"
	other.LastBalance.Unit = source.LastBalance.Unit
	other.BalanceConversionID = source.BalanceConversionID
	require.NotEqual(t, account.ID, source.AccountID)
	require.Equal(t, source.AccountID, other.AccountID)

	var input PortalWalletSync
	require.NoError(t, json.Unmarshal([]byte(`{"bindings":[{"account_id":1,"source_id":"source1","revision":7}]}`), &input))
	input.Bindings[0].Marker = SourcesBalanceMarker(account, m.IdentitySecret)
	now := time.Now().UTC()
	for i := 0; i <= 36; i++ {
		reading := *source.LastBalance
		reading.CheckedAt = now.Add(-time.Duration(36-i) * 10 * time.Minute)
		reading.Remaining = strconv.Itoa(100 - i)
		source.LastBalance = &reading
		input.GeneratedAt = now.Add(time.Duration(i+1) * time.Millisecond)
		input.Sources = []PortalWalletSource{source, other}
		require.NoError(t, m.SyncPortal(ctx, input))
		// The legacy file is not needed after the canonical link is imported.
		input.Bindings = nil
	}
	require.Len(t, samples.byAccount[account.ID], 37)
	require.Empty(t, samples.byAccount[source.AccountID])
	require.Equal(t, source.AccountID, samples.byAccount[account.ID][0].BalanceAccountID)
	row := func() WalletOverviewRow {
		state, err := repo.Read(ctx)
		require.NoError(t, err)
		overview := BuildWalletOverview(walletOverviewInput{
			Now: input.GeneratedAt, RateHours: 24, Accounts: []*Account{account}, Registry: state, Samples: samples.byAccount,
			Hourly: map[int64][]WalletHourlyCost{account.ID: {{AccountID: account.ID, Bucket: input.GeneratedAt.Add(-time.Hour), Cost: 1}}},
		})
		require.Len(t, overview.Rows, 1)
		return overview.Rows[0]
	}
	measured := row()
	require.Equal(t, "measured", measured.RateSource)
	require.Equal(t, "CNY", measured.RateUnit)
	require.Equal(t, 6.0, *measured.RatePerHour)
	require.NotNil(t, measured.HoursRemaining)

	// The upstream quota stays put, but the site changes its conversion by half.
	input.GeneratedAt = input.GeneratedAt.Add(time.Millisecond)
	reading := *source.LastBalance
	reading.Remaining = "32"
	reading.CheckedAt = input.GeneratedAt
	source.LastBalance = &reading
	source.BalanceConversionID = strings.Repeat("b", 64)
	input.Sources[0] = source
	require.NoError(t, m.SyncPortal(ctx, input))
	changedFactor := row()
	require.Equal(t, "CNY", changedFactor.Balance.Unit)
	require.Equal(t, "USD", changedFactor.RateUnit)
	require.NotEqual(t, "measured", changedFactor.RateSource)
	require.Nil(t, changedFactor.HoursRemaining)
	require.NotEqual(t, samples.byAccount[account.ID][36].Identity, samples.byAccount[account.ID][37].Identity)

	// Returning to the old conversion does not cross the intervening change.
	input.GeneratedAt = input.GeneratedAt.Add(time.Millisecond)
	reading = *source.LastBalance
	reading.Remaining = "64"
	reading.CheckedAt = input.GeneratedAt
	source.LastBalance = &reading
	source.BalanceConversionID = other.BalanceConversionID
	input.Sources[0] = source
	require.NoError(t, m.SyncPortal(ctx, input))
	require.NotEqual(t, "measured", row().RateSource)

	input.GeneratedAt = input.GeneratedAt.Add(time.Millisecond)
	reading = *source.LastBalance
	reading.Unit = "TOKENS"
	reading.CheckedAt = input.GeneratedAt
	source.LastBalance = &reading
	input.Sources[0] = source
	require.NoError(t, m.SyncPortal(ctx, input))
	changedUnit := row()
	require.Equal(t, "USD", changedUnit.RateUnit)
	require.Nil(t, changedUnit.HoursRemaining)

	// Old Portal payloads still update the displayed balance. The last reading
	// has no conversion provenance and must not lend credibility to v1 history.
	input.GeneratedAt = input.GeneratedAt.Add(time.Millisecond)
	reading = *source.LastBalance
	reading.CheckedAt = input.GeneratedAt
	source.LastBalance = &reading
	source.BalanceConversionID = ""
	input.Sources[0] = source
	knownSamples := len(samples.byAccount[account.ID])
	require.NoError(t, m.SyncPortal(ctx, input))
	require.Len(t, samples.byAccount[account.ID], knownSamples)
	legacy := row()
	require.Equal(t, "64", legacy.Balance.Remaining)
	require.Empty(t, legacy.Balance.sampleIdentity)
	require.NotEqual(t, "measured", legacy.RateSource)

	require.NoError(t, m.BindSource(ctx, account.ID, other.ID, other.Revision, 7, 9))
	relinked := row()
	require.Equal(t, "CNY", relinked.Balance.Unit)
	require.Equal(t, "USD", relinked.RateUnit)
	require.Nil(t, relinked.HoursRemaining, "a different source with the same upstream user ID must not reuse history")
}
