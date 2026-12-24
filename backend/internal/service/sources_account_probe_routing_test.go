//go:build unit

package service

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// Execute the actual read against a synthetic schema. Native eligibility comes
// from the scheduler repo, independently of the cached isolation snapshot.
func probeRoutingGateway(t testing.TB, advanced, batch bool) (*OpenAIGatewayService, []Account) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`
CREATE TABLE accounts (id INTEGER PRIMARY KEY, platform TEXT, deleted_at INTEGER);
CREATE TABLE account_groups (account_id INTEGER, group_id INTEGER);
CREATE TABLE sources_account_probe_plans (account_id INTEGER PRIMARY KEY, isolated BOOLEAN, guard_enabled BOOLEAN);
INSERT INTO accounts VALUES (1,'openai',NULL),(2,'openai',NULL),(3,'openai',NULL),
                            (4,'openai',NULL),(5,'openai',1),(6,'grok',NULL);
INSERT INTO account_groups VALUES (1,11),(1,22),(2,11),(4,11),(5,11),(6,11);
INSERT INTO sources_account_probe_plans VALUES (1,true,true),(2,false,true),(3,true,true),
                                              (4,true,false),(5,true,true),(6,true,true);`)
	require.NoError(t, err)

	accounts := []Account{
		{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{11, 22}},
		{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{11}, Priority: 5},
		{ID: 6, Platform: PlatformGrok, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{11}},
	}
	svc := newLegacySchedulerDecisionTestService(accounts, batch, schedulerTestConcurrencyCache{})
	svc.accountRepo = schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: accounts}}
	svc.cfg.Gateway.OpenAIWS.LBTopK = 1
	svc.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService(strconv.FormatBool(advanced))
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	svc.probeGuard = newAccountProbeRoutingGuard(db)
	return svc, accounts
}

func TestAccountProbeRoutingNativeEligibilityPerGroup(t *testing.T) {
	for _, mode := range []struct {
		name            string
		advanced, batch bool
	}{
		{"legacy_priority", false, false},
		{"legacy_load", false, true},
		{"advanced", true, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			svc, accounts := probeRoutingGateway(t, mode.advanced, mode.batch)
			ctx := t.Context()
			group := int64(11)
			require.NoError(t, svc.BindStickySession(ctx, &group, "movable", 1))
			pick := func(groupID int64, session string, excluded map[int64]struct{}, want int64) {
				t.Helper()
				selection, decision, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", session, "gpt-5.1", excluded, OpenAIUpstreamTransportAny, false)
				if want == 0 {
					require.ErrorIs(t, err, ErrNoAvailableAccounts)
					require.Nil(t, selection)
					return
				}
				require.NoError(t, err)
				require.NotNil(t, selection)
				defer selection.ReleaseFunc()
				require.Equal(t, want, selection.Account.ID)
				require.Equal(t, want, decision.SelectedAccountID)
			}

			pick(11, "movable", nil, 2) // preference precedes sticky and Top-K
			pick(22, "", nil, 1)        // same account is the other group's only choice
			excluded := map[int64]struct{}{2: {}}
			pick(11, "", excluded, 1)
			require.Equal(t, map[int64]struct{}{2: {}}, excluded)
			excluded[1] = struct{}{}
			pick(11, "", excluded, 0)

			// These changes must take effect without invalidating the probe cache.
			accounts[1].Credentials = map[string]any{"model_mapping": map[string]any{"other": "other"}}
			pick(11, "", nil, 1)
			accounts[1].Credentials = nil
			accounts[1].Schedulable = false
			pick(11, "", nil, 1)
			accounts[0].Schedulable = false
			pick(11, "", nil, 0)
			pick(22, "", nil, 0)
			require.False(t, accounts[0].Schedulable)
			require.False(t, accounts[1].Schedulable)

			accounts[0].Schedulable, accounts[1].Schedulable = true, true
			_, err := svc.probeGuard.db.Exec("UPDATE sources_account_probe_plans SET isolated = true WHERE account_id = 2")
			require.NoError(t, err)
			svc.probeGuard.invalidate()
			pick(11, "", map[int64]struct{}{1: {}}, 2) // simultaneous isolation cannot empty either pool
			pick(22, "", nil, 1)
			_, err = svc.probeGuard.db.Exec("UPDATE sources_account_probe_plans SET guard_enabled = false WHERE account_id = 1")
			require.NoError(t, err)
			svc.probeGuard.invalidate()
			pick(11, "", nil, 1)
			require.True(t, accounts[0].Schedulable)
			require.True(t, accounts[1].Schedulable)
		})
	}
}

func TestAccountProbeRoutingPreviousResponse(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run("advanced="+strconv.FormatBool(advanced), func(t *testing.T) {
			svc, _ := probeRoutingGateway(t, advanced, true)
			ctx := t.Context()
			group := int64(11)
			const response = "resp_synthetic_probe_owner"
			store := svc.getOpenAIWSStateStore()
			require.NoError(t, store.BindResponseAccount(ctx, group, response, 1, time.Hour))
			for _, canMove := range []bool{false, true, false} {
				selection, decision, err := svc.SelectAccountWithSchedulerForCapability(ctx, &group, response, "", "gpt-5.1", nil,
					OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityResponses, false, canMove, false)
				require.NoError(t, err)
				require.NotNil(t, selection)
				selection.ReleaseFunc()
				require.Equal(t, !canMove, decision.StickyPreviousHit)
				if canMove {
					require.Equal(t, int64(2), selection.Account.ID)
				} else {
					require.Equal(t, int64(1), selection.Account.ID)
				}
				owner, err := store.GetResponseAccount(ctx, group, response)
				require.NoError(t, err)
				require.Equal(t, int64(1), owner)
			}
		})
	}
}

func TestAccountProbeRoutingWaitPlanAndProxyCircuit(t *testing.T) {
	svc, accounts := probeRoutingGateway(t, true, true)
	ctx := t.Context()
	group, proxy := int64(11), int64(7)
	pick := func() *AccountSelectionResult {
		t.Helper()
		selection, _, err := svc.SelectAccountWithScheduler(ctx, &group, "", "", "gpt-5.1", nil, OpenAIUpstreamTransportAny, false)
		require.NoError(t, err)
		require.NotNil(t, selection)
		return selection
	}
	svc.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{acquireResults: map[int64]bool{2: false}})
	waiting := pick()
	require.False(t, waiting.Acquired)
	require.NotNil(t, waiting.WaitPlan)
	require.Equal(t, int64(2), waiting.WaitPlan.AccountID)

	svc.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{})
	accounts[0].ProxyID, accounts[1].ProxyID = &proxy, &proxy
	circuit := newOpenAIProxyStreamCircuit(openAIProxyStreamCircuitSettings{failureThreshold: 1})
	svc.openaiProxyStreamCircuit = circuit
	circuit.recordFailure(circuitTestKey(2, proxy), time.Now())
	healthyProxy := pick()
	healthyProxy.ReleaseFunc()
	require.Equal(t, int64(1), healthyProxy.Account.ID, "do not force a native proxy bypass")
	circuit.recordFailure(circuitTestKey(1, proxy), time.Now())
	bypassed := pick()
	bypassed.ReleaseFunc()
	require.Equal(t, int64(2), bypassed.Account.ID, "prefer non-isolated accounts within native proxy fail-open")
	require.Equal(t, 2, circuit.activeBlockCount(time.Now()))
}

func TestAccountProbeRoutingScopeAndDirectSelectors(t *testing.T) {
	svc, accounts := probeRoutingGateway(t, false, true)
	ctx := t.Context()
	group := int64(11)
	cold := svc.probeGuard.cache.Load()
	other, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, &group, "", "", "", nil,
		OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, false, PlatformGrok)
	require.NoError(t, err)
	require.NotNil(t, other)
	other.ReleaseFunc()
	require.Equal(t, PlatformGrok, other.Account.Platform)
	pool := WithCompositeCandidatePlatforms(ctx, []string{PlatformOpenAI, PlatformGrok})
	denied := WithCompositePoolDeniedPlatforms(pool, []string{PlatformOpenAI})
	require.Empty(t, svc.probeIsolatedAccounts(denied, &group, PlatformGrok))
	require.Same(t, cold, svc.probeGuard.cache.Load(), "non-OpenAI requests must not even load the guard")
	require.Equal(t, map[int64]struct{}{1: {}}, svc.probeIsolatedAccounts(pool, &group, PlatformGrok))

	excluded := map[int64]struct{}{9: {}}
	first, _ := svc.accountProbePasses(ctx, &group, PlatformOpenAI, excluded)
	require.Equal(t, map[int64]struct{}{1: {}, 9: {}}, first.excluded)
	delete(first.excluded, 1)
	require.Equal(t, map[int64]struct{}{9: {}}, excluded)
	require.Equal(t, map[int64]struct{}{3: {}}, svc.probeIsolatedAccounts(ctx, nil, PlatformOpenAI))
	svc.cfg.RunMode = config.RunModeSimple
	require.Equal(t, map[int64]struct{}{1: {}, 3: {}}, svc.probeIsolatedAccounts(ctx, &group, PlatformOpenAI))
	svc.cfg.SimpleMode.GroupIsolation = true

	for _, want := range []int64{2, 1} {
		accounts[1].Schedulable = want == 2
		model, err := svc.SelectAccountForModelWithExclusions(ctx, &group, "", "", excluded)
		require.NoError(t, err)
		require.Equal(t, want, model.ID)
		count, err := svc.SelectAccountForTokenCount(ctx, &group, "", "", "", PlatformOpenAI)
		require.NoError(t, err)
		require.Equal(t, want, count.ID)
		load, err := svc.SelectAccountWithLoadAwareness(ctx, &group, "", "", excluded)
		require.NoError(t, err)
		load.ReleaseFunc()
		require.Equal(t, want, load.Account.ID)
	}
	require.Equal(t, map[int64]struct{}{9: {}}, excluded)
}

func TestAccountProbeRoutingSingleflightAndFailOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		g := newAccountProbeRoutingGuard(db)
		ctx := t.Context()
		rows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"account_id", "group_id"}) }
		mock.ExpectQuery(accountProbeRoutingSQL).WillDelayFor(5 * time.Millisecond).
			WillReturnRows(rows().AddRow(1, 11).AddRow(1, 22)).RowsWillBeClosed()
		var wg sync.WaitGroup
		results := make([]*accountProbeRoutingSnapshot, 32)
		for i := range results {
			wg.Go(func() { results[i] = g.snapshot(ctx) })
		}
		wg.Wait()
		require.NotNil(t, results[0])
		require.Len(t, results[0].byGroup, 2)
		for _, result := range results {
			require.Same(t, results[0], result)
		}

		<-time.After(accountProbeRoutingTTL)
		mock.ExpectQuery(accountProbeRoutingSQL).WillReturnRows(rows().AddRow(1, 11).AddRow(2, 11).
			RowError(1, errors.New("read failed"))).RowsWillBeClosed()
		open := g.snapshot(ctx)
		require.Empty(t, open.all, "discard both stale and partial isolation results")
		require.Same(t, open, g.snapshot(ctx), "a failed refresh must not become a per-request query")

		g.invalidate()
		mock.ExpectQuery(accountProbeRoutingSQL).WillReturnRows(rows().AddRow(2, 11)).RowsWillBeClosed()
		require.Equal(t, map[int64]struct{}{2: {}}, g.snapshot(ctx).all)
		g.invalidate()
		mock.ExpectQuery(accountProbeRoutingSQL).WillDelayFor(2 * accountProbeRoutingTimeout).WillReturnRows(rows().AddRow(1, 11))
		cold := g.cache.Load()
		start := time.Now()
		require.Nil(t, g.snapshot(ctx), "cold wait is shorter than the query deadline")
		require.Equal(t, accountProbeRoutingColdWait, time.Since(start))
		<-cold.done
		require.Equal(t, accountProbeRoutingTimeout, time.Since(start))
		require.Empty(t, g.snapshot(ctx).all, "the bounded query must fail open before a delayed result arrives")
		require.NoError(t, mock.ExpectationsWereMet())
		var disabled *accountProbeRoutingGuard
		disabled.invalidate()
		require.Nil(t, disabled.snapshot(ctx))
		require.Nil(t, newAccountProbeRoutingGuard(nil).snapshot(ctx))
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.Nil(t, g.snapshot(canceled))
		require.False(t, (accountProbeRoutingPass{ctx: canceled}).availableAfter(ErrNoAvailableAccounts))
		require.False(t, (accountProbeRoutingPass{ctx: ctx}).availableAfter(errors.New("selection failure")))
	})
}

func TestAccountProbeRoutingStaleTopKDoesNotHideLastAccount(t *testing.T) {
	svc, accounts := probeRoutingGateway(t, true, true)
	svc.cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Priority = 1
	accounts[0].Priority = 10
	stale := accounts[1]
	accounts[1].Schedulable = false // disabled after the snapshot was published
	svc.schedulerSnapshot = &SchedulerSnapshotService{cache: &openAISnapshotCacheStub{
		snapshotAccounts: []*Account{&accounts[0], &stale},
		accountsByID:     map[int64]*Account{1: &accounts[0], 2: &stale},
	}}
	group := int64(11)
	selection, _, err := svc.SelectAccountWithScheduler(t.Context(), &group, "", "", "gpt-5.1", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.NotNil(t, selection)
	selection.ReleaseFunc()
	require.Equal(t, int64(1), selection.Account.ID)
}

type probeRoutingReadCounter struct {
	*openAISnapshotCacheStub
	GroupRepository
	groups, buckets int
}

func (r *probeRoutingReadCounter) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	r.groups++
	return &Group{ID: id, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true}, nil
}

func (r *probeRoutingReadCounter) GetSnapshot(ctx context.Context, bucket SchedulerBucket) ([]*Account, bool, error) {
	r.buckets++
	return r.openAISnapshotCacheStub.GetSnapshot(ctx, bucket)
}

func TestAccountProbeRoutingReusesNativeReads(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run("advanced="+strconv.FormatBool(advanced), func(t *testing.T) {
			svc, accounts := probeRoutingGateway(t, advanced, false)
			group := int64(22)
			counter := &probeRoutingReadCounter{openAISnapshotCacheStub: &openAISnapshotCacheStub{
				snapshotAccounts: []*Account{&accounts[0]},
				accountsByID:     map[int64]*Account{1: &accounts[0]},
			}}
			svc.schedulerSnapshot = &SchedulerSnapshotService{cache: counter, groupRepo: counter}
			pick := func(guard *accountProbeRoutingGuard, session string, buckets int) int {
				t.Helper()
				svc.probeGuard = guard
				counter.groups, counter.buckets = 0, 0
				selection, _, err := svc.SelectAccountWithScheduler(t.Context(), &group, "", session, "", nil, OpenAIUpstreamTransportAny, false)
				require.NoError(t, err)
				require.NotNil(t, selection)
				selection.ReleaseFunc()
				require.Equal(t, int64(1), selection.Account.ID)
				require.Equal(t, buckets, counter.buckets)
				return counter.groups
			}
			guard := svc.probeGuard
			native := pick(nil, "", 1)
			require.Equal(t, native, pick(guard, "", 1), "a real fallback must not repeat native group or bucket reads")
			_, err := guard.db.Exec("UPDATE sources_account_probe_plans SET guard_enabled = false")
			require.NoError(t, err)
			guard.invalidate()
			require.Equal(t, native, pick(guard, "", 1))
			require.Empty(t, guard.cache.Load().all)
			require.NoError(t, svc.BindStickySession(t.Context(), &group, "sticky", 1))
			require.Equal(t, pick(nil, "sticky", 0), pick(guard, "sticky", 0))
		})
	}
}

func TestAccountProbeRoutingInvalidationDuringRefresh(t *testing.T) {
	var g *accountProbeRoutingGuard
	var once sync.Once
	// Invalidate between starting a query and receiving its obsolete rows.
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		once.Do(func() { g.invalidate() })
		return sqlmock.QueryMatcherEqual.Match(expected, actual)
	})))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	g = newAccountProbeRoutingGuard(db)
	for _, id := range []int64{1, 2} {
		mock.ExpectQuery(accountProbeRoutingSQL).WillReturnRows(sqlmock.NewRows([]string{"account_id", "group_id"}).AddRow(id, 11))
	}
	require.Empty(t, g.snapshot(t.Context()).all)
	require.Equal(t, map[int64]struct{}{2: {}}, g.snapshot(t.Context()).all)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAccountProbeRoutingExhaustsImageTiersBeforeFallback(t *testing.T) {
	svc, accounts := probeRoutingGateway(t, false, false)
	accounts[1].Extra = map[string]any{AccountExtraOpenAIImageSizeTiers: []string{"1K"}}
	group := int64(11)
	for _, tc := range []struct {
		size string
		want int64
	}{{"auto", 2}, {"3840x2160", 1}} {
		ctx := WithOpenAIImageSizeRouting(t.Context(), tc.size)
		selection, _, err := svc.SelectAccountWithSchedulerForImages(ctx, &group, "", "gpt-image-2", nil, OpenAIImagesCapabilityNative)
		require.NoError(t, err)
		require.NotNil(t, selection)
		selection.ReleaseFunc()
		require.Equal(t, tc.want, selection.Account.ID)
	}
}

func TestAccountProbeRoutingKeepsNativeFailureClassification(t *testing.T) {
	svc, accounts := probeRoutingGateway(t, false, true)
	group := int64(11)
	accounts[0].Schedulable = false
	accounts[1].Extra = map[string]any{"openai_compact_supported": false}
	pick := func(compact bool) error {
		t.Helper()
		selection, _, err := svc.SelectAccountWithScheduler(t.Context(), &group, "", "", "gpt-5.4", nil, OpenAIUpstreamTransportAny, compact)
		require.Nil(t, selection)
		return err
	}
	require.ErrorIs(t, pick(true), ErrNoAvailableCompactAccounts)

	accounts[1].Extra = map[string]any{modelRateLimitsKey: map[string]any{
		"gpt-5.4": map[string]any{"rate_limit_reset_at": time.Now().Add(time.Hour).Format(time.RFC3339)},
	}}
	err := pick(false)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.ErrorContains(t, err, "model_rate_limited=1")
}

func TestAccountProbeRoutingRefreshAheadIsNonblocking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		require.NoError(t, err)
		defer func() { _ = db.Close() }()
		g := newAccountProbeRoutingGuard(db)
		rows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"account_id", "group_id"}) }
		mock.ExpectQuery(accountProbeRoutingSQL).WillReturnRows(rows())
		current := g.snapshot(t.Context())
		require.Empty(t, current.all)

		// Both disabled -> isolated and isolated -> resumed use only one
		// refresh, and not even the request starting it waits for SQL.
		for _, isolated := range []bool{true, false} {
			<-time.After(accountProbeRoutingTTL - accountProbeRoutingRefresh)
			next := rows()
			if isolated {
				next.AddRow(1, 11)
			}
			mock.ExpectQuery(accountProbeRoutingSQL).WillDelayFor(10 * time.Millisecond).WillReturnRows(next)
			start := time.Now()
			for range 100 {
				require.Same(t, current, g.snapshot(t.Context()))
			}
			require.Zero(t, time.Since(start))
			<-current.done
			current = g.cache.Load()
			require.Equal(t, isolated, len(current.all) > 0)
		}
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAccountProbeRoutingDisabledFastPath(t *testing.T) {
	svc, _ := probeRoutingGateway(t, true, true)
	group := int64(11)
	g := svc.probeGuard
	_, err := g.db.Exec("UPDATE sources_account_probe_plans SET guard_enabled = false")
	require.NoError(t, err)
	ctx := t.Context()
	require.Empty(t, g.snapshot(ctx).all)
	for _, guard := range []*accountProbeRoutingGuard{nil, newAccountProbeRoutingGuard(nil), g} {
		svc.probeGuard = guard
		excluded := map[int64]struct{}{1: {}}
		require.Zero(t, testing.AllocsPerRun(100, func() {
			first, fallback := svc.accountProbePasses(ctx, &group, PlatformOpenAI, excluded)
			if first.ctx != ctx || fallback.ctx != nil {
				t.Fatal("disabled guard must not install a pool or a second pass")
			}
		}))
	}
}

// Measure the entire native selection, not just the cached map lookup. The
// synthetic repository and slot cache make no SQL or network calls.
func BenchmarkAccountProbeRouting(b *testing.B) {
	for _, advanced := range []bool{false, true} {
		for _, mode := range []string{"nil", "disabled", "isolated", "reserve"} {
			b.Run("advanced="+strconv.FormatBool(advanced)+"/"+mode, func(b *testing.B) {
				svc, _ := probeRoutingGateway(b, advanced, true)
				group := int64(11)
				switch mode {
				case "nil":
					svc.probeGuard = nil
				case "disabled":
					_, err := svc.probeGuard.db.Exec("UPDATE sources_account_probe_plans SET guard_enabled = false")
					require.NoError(b, err)
				case "reserve":
					group = 22
				}
				ctx := b.Context()
				_ = svc.probeGuard.snapshot(ctx)
				b.ReportAllocs()
				for b.Loop() {
					selection, _, err := svc.SelectAccountWithScheduler(ctx, &group, "", "", "gpt-5.1", nil, OpenAIUpstreamTransportAny, false)
					if err != nil {
						b.Fatal(err)
					}
					selection.ReleaseFunc()
				}
			})
		}
	}
}
