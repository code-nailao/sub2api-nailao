//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSourcesNonStreamingAdmissionDefaults(t *testing.T) {
	for _, tc := range []struct {
		name  string
		extra map[string]any
		want  bool
	}{
		{"legacy", nil, true},
		{"enabled", map[string]any{SupportsNonStreamingExtraKey: true}, true},
		{"disabled", map[string]any{SupportsNonStreamingExtraKey: false}, false},
		{"legacy_unknown", map[string]any{SupportsNonStreamingExtraKey: "false"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{Extra: tc.extra}
			require.Equal(t, tc.want, account.SupportsNonStreaming())
			require.Equal(t, tc.want, AccountSupportsTextGenerationStream(WithTextGenerationStream(context.Background(), false), account))
			require.True(t, AccountSupportsTextGenerationStream(WithTextGenerationStream(context.Background(), true), account))
			require.True(t, AccountSupportsTextGenerationStream(context.Background(), account), "unmarked media and utility calls are unchanged")
		})
	}
}

type nonStreamingRecheckRepo struct {
	AccountRepository
	account *Account
	err     error
	calls   int
}

func (r *nonStreamingRecheckRepo) GetByID(context.Context, int64) (*Account, error) {
	r.calls++
	return r.account, r.err
}

func TestSourcesNonStreamingRecheckUsesAuthoritativeCapability(t *testing.T) {
	selected := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	latest := *selected
	latest.Extra = map[string]any{SupportsNonStreamingExtraKey: false}
	repo := &nonStreamingRecheckRepo{account: &latest}
	ctx := WithTextGenerationStream(context.Background(), false)
	_, err := recheckTextGenerationStreamAccount(ctx, selected, repo)
	require.ErrorIs(t, err, ErrNonStreamingAccountUnsupported)
	require.Equal(t, 1, repo.calls)
	_, err = recheckTextGenerationStreamAccount(WithTextGenerationStream(ctx, true), selected, repo)
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls, "streaming must not add a database lookup")
	repo.err = errors.New("database unavailable")
	_, err = recheckTextGenerationStreamAccount(ctx, selected, repo)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNonStreamingAccountUnsupported, "lookup failures are not evidence of missing support")
	require.NotErrorIs(t, err, ErrNoAvailableAccounts, "lookup failures must not be mistaken for a missing row")
	repo.account, repo.err = nil, ErrAccountNotFound
	_, err = recheckTextGenerationStreamAccount(ctx, selected, repo)
	require.ErrorIs(t, err, ErrNoAvailableAccounts, "a confirmed missing row allows pre-send reselection")
}

func TestSourcesNonStreamingDiagnosisSeparatesCapabilityAndCapacity(t *testing.T) {
	groupID := int64(81)
	until := time.Now().Add(time.Minute)
	base := Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Status: StatusActive, Schedulable: true,
		AccountGroups: []AccountGroup{{GroupID: groupID}},
		Credentials:   map[string]any{"model_mapping": map[string]any{"test-model": "test-model"}},
		Extra:         map[string]any{SupportsNonStreamingExtraKey: false},
	}
	for _, tc := range []struct {
		name  string
		other *Account
		want  bool
	}{
		{name: "all_disabled", want: true},
		{name: "supported_but_rate_limited", other: &Account{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			AccountGroups: []AccountGroup{{GroupID: groupID}}, RateLimitResetAt: &until,
		}, want: false},
		{name: "support_only_for_other_model", other: &Account{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			AccountGroups: []AccountGroup{{GroupID: groupID}},
			Credentials:   map[string]any{"model_mapping": map[string]any{"different-model": "different-model"}},
		}, want: true},
		{name: "embedding_only_does_not_support_text_generation", other: &Account{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			AccountGroups: []AccountGroup{{GroupID: groupID}},
			Credentials:   map[string]any{"openai_capabilities": []string{"embeddings"}},
		}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := []Account{base}
			if tc.other != nil {
				accounts = append(accounts, *tc.other)
			}
			repo := &mockAccountRepoForPlatform{accounts: accounts}
			generic := &GatewayService{accountRepo: repo, cfg: testConfig()}
			openai := &OpenAIGatewayService{accountRepo: repo, cfg: testConfig()}
			for name, svc := range map[string]ModelAvailabilityDiagnoser{"generic": generic, "openai": openai} {
				t.Run(name, func(t *testing.T) {
					diag := svc.DiagnoseModelAvailabilityForPlatform(context.Background(), &groupID, "test-model", PlatformOpenAI)
					require.True(t, diag.HasModelSupport)
					require.Equal(t, tc.want, diag.NonStreamingUnsupported)
				})
			}
		})
	}
}

func TestSourcesNonStreamingDiagnosisRefreshAfterEnablingBusyAccount(t *testing.T) {
	for _, kind := range []string{"generic", "openai"} {
		t.Run(kind, func(t *testing.T) {
			repo, groupID := newCountingModelAvailabilityRepo()
			repo.accounts[0].Extra = map[string]any{SupportsNonStreamingExtraKey: false}
			var svc ModelAvailabilityDiagnoser
			if kind == "generic" {
				svc = &GatewayService{accountRepo: repo, cfg: testConfig()}
			} else {
				svc = &OpenAIGatewayService{accountRepo: repo, cfg: testConfig()}
			}
			ctx := context.Background()
			require.True(t, svc.DiagnoseModelAvailabilityForPlatform(ctx, &groupID, "gpt-5", PlatformOpenAI).NonStreamingUnsupported)
			until := time.Now().Add(time.Minute)
			repo.accounts[0].Extra[SupportsNonStreamingExtraKey] = true
			repo.accounts[0].RateLimitResetAt = &until
			fresh := svc.DiagnoseModelAvailabilityForPlatform(WithFreshNonStreamingDiagnosis(ctx), &groupID, "gpt-5", PlatformOpenAI)
			require.False(t, fresh.NonStreamingUnsupported, "an enabled but busy account must retain a temporary availability error")
			require.Equal(t, int64(2), repo.calls.Load())
		})
	}
}

func TestSourcesNonStreamingDoesNotRestrictIndependentToolSupplier(t *testing.T) {
	account := deepSeekToolsTestAccount(12, true)
	account.Extra[SupportsNonStreamingExtraKey] = false
	h := newDeepSeekToolsHarness(t, []Account{account}, nil)
	key := deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10)
	ctx := WithTextGenerationStream(context.Background(), false)
	supplier, release, err := h.svc.selectDeepSeekToolAccount(ctx, key, nil)
	require.NoError(t, err)
	require.Equal(t, account.ID, supplier.ID)
	release()
	require.True(t, IsNonStreamingTextGeneration(ctx), "child tool selection must not alter parent admission")
}

type nonStreamingCombinedRecheckRepo struct {
	*nonStreamingRecheckRepo
	calls     int
	groups    GroupRepository
	groupIDs  [2]int64
	selection *Account
}

func (r *nonStreamingCombinedRecheckRepo) CheckCurrentNonStreamingAdmission(_ context.Context, groups GroupRepository, account *Account, authenticatedID, effectiveID int64) (bool, error) {
	r.calls++
	r.groups = groups
	r.groupIDs = [2]int64{authenticatedID, effectiveID}
	r.selection = account
	return true, ErrNonStreamingGroupUnsupported
}

func TestSourcesNonStreamingRecheckDispatchesCombinedLookupOnlyForNonStreaming(t *testing.T) {
	selected := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	authenticatedID, effectiveID := int64(2), int64(3)
	groups := &struct{ GroupRepository }{}
	for _, kind := range []string{"generic", "openai"} {
		t.Run(kind, func(t *testing.T) {
			accounts := &nonStreamingCombinedRecheckRepo{nonStreamingRecheckRepo: &nonStreamingRecheckRepo{account: selected}}
			var recheck func(context.Context, *Account, *int64, *int64) (*Account, error)
			if kind == "generic" {
				svc := &GatewayService{accountRepo: accounts, groupRepo: groups}
				recheck = svc.RecheckTextGenerationStreamAccount
			} else {
				svc := &OpenAIGatewayService{accountRepo: accounts, schedulerSnapshot: &SchedulerSnapshotService{groupRepo: groups}}
				recheck = svc.RecheckTextGenerationStreamAccount
			}
			ctx := context.Background()
			for _, mode := range []context.Context{ctx, WithTextGenerationStream(ctx, true)} {
				got, err := recheck(mode, selected, &authenticatedID, &effectiveID)
				require.NoError(t, err)
				require.Same(t, selected, got)
			}
			require.Zero(t, accounts.calls)
			got, err := recheck(WithTextGenerationStream(ctx, false), selected, &authenticatedID, &effectiveID)
			require.ErrorIs(t, err, ErrNonStreamingGroupUnsupported)
			require.Same(t, selected, got)
			require.Same(t, selected, accounts.selection)
			require.Same(t, groups, accounts.groups)
			require.Equal(t, [2]int64{authenticatedID, effectiveID}, accounts.groupIDs)
			require.Equal(t, 1, accounts.calls)
			require.Zero(t, accounts.nonStreamingRecheckRepo.calls)
		})
	}
}
