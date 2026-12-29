//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUsageNotificationForecastQueueSaturation(t *testing.T) {
	s := NewBalanceNotifyService(nil, nil, nil)
	s.Forecast = sourcesforecast.New(nil, nil)
	s.forecastWorker = newUsageNotificationWorker()
	defer s.Stop()
	gate := make(chan struct{})
	defer close(gate)
	started := make(chan struct{}, usageNotificationWorkers)
	for range usageNotificationWorkers {
		require.True(t, s.forecastWorker.submit(func(context.Context) { started <- struct{}{}; <-gate }))
	}
	for range usageNotificationWorkers {
		<-started
	}
	for range usageNotificationQueueSize {
		require.True(t, s.forecastWorker.submit(func(context.Context) { <-gate }))
	}
	balance := 5.0
	s.submitUsageNotifications(&postUsageBillingParams{User: &User{ID: 1}, Cost: &CostBreakdown{ActualCost: 1}, DeductionKey: "fixture"}, nil, &UsageBillingApplyResult{Applied: true, NewBalance: &balance, Settlement: &UsageBalanceSettlement{
		Amount: 1, Balance: decimal.NewFromFloat(balance), Frozen: decimal.NewFromInt(1), TotalRecharged: decimal.NewFromInt(20),
	}})
	require.Equal(t, uint64(1), s.Forecast.LostSamples())
}

func TestUsageNotificationForecastOnlyCountsAppliedBalance(t *testing.T) {
	server := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer cache.Close()
	s := NewBalanceNotifyService(nil, nil, nil)
	s.Forecast = sourcesforecast.New(nil, cache)
	s.forecastWorker = newUsageNotificationWorker()
	defer s.Stop()
	balance := 10.0
	p := &postUsageBillingParams{User: &User{ID: 1}, Cost: &CostBreakdown{ActualCost: 2, TotalCost: 9}, DeductionKey: "fixture"}
	applied := &UsageBillingApplyResult{Applied: true, NewBalance: &balance, Settlement: &UsageBalanceSettlement{
		Amount: 1, Balance: decimal.NewFromFloat(balance), Frozen: decimal.NewFromInt(1), TotalRecharged: decimal.NewFromInt(20),
	}}
	submit := func(result *UsageBillingApplyResult) { s.submitUsageNotifications(p, nil, result) }
	submit(nil)
	submit(&UsageBillingApplyResult{Applied: false, NewBalance: &balance})
	submit(&UsageBillingApplyResult{Applied: true})
	submit(&UsageBillingApplyResult{Applied: true, NewBalance: &balance})
	p.IsSubscriptionBill = true
	submit(applied)
	p.IsSubscriptionBill = false
	p.BalanceAlreadyReserved = true
	submit(applied)
	require.Empty(t, server.Keys())
	p.BalanceAlreadyReserved = false
	submit(applied)
	submit(applied)
	require.Eventually(t, func() bool {
		for _, key := range server.Keys() {
			if strings.HasPrefix(key, "sources:forecast:1:") {
				v, _ := server.Get(key)
				return v == "100000000"
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)
	require.Equal(t, 10.0, balance)
}

type runwayHistory struct {
	AccountWalletSamplesRepository
	samples []WalletBalanceSample
	calls   int
}

func (r *runwayHistory) Since(_ context.Context, ids []int64, _ time.Time) ([]WalletBalanceSample, error) {
	r.calls++
	if len(ids) != 1 || ids[0] != 1 {
		return nil, ErrWalletSetup
	}
	return r.samples, nil
}
func TestWalletRunwayInboxOnlyUsesNewVerifiedObservations(t *testing.T) {
	m, repo, snap, mail := managedWalletFixture(t)
	ctx := t.Context()
	enabled := true
	w, err := m.Save(ctx, 1, 1, WalletSettingsInput{Name: "fixture", Provider: "sub", RepresentativeID: 1, Members: []int64{1, 2}, ConfirmShared: true, RunwayInbox: &enabled})
	require.NoError(t, err)
	samples := &runwayHistory{}
	m.Samples = samples
	base := time.Now().UTC().Add(-time.Hour)
	w.UpdatedAt = base
	repo.state.Profiles[w.ID] = w
	observe := func(now time.Time, end int, probing bool) *walletRunwayNotice {
		samples.samples = runwaySamples(1, snap.row.Identity, now, 11)
		for i := range samples.samples {
			samples.samples[i].Remaining = strconv.Itoa(end + 11 - i)
		}
		v := AccountWallet{Status: "ready", CheckedAt: &now, Unit: "USD", Remaining: strconv.Itoa(end), Querying: probing}
		state, err := repo.Read(ctx)
		require.NoError(t, err)
		m.updateRunwayInbox(ctx, state, state.Profiles[w.ID], walletObservation{Value: v, Names: []string{"a", "b"}, Valid: true}, now)
		return repo.state.Profiles[w.ID].Runway
	}
	at := base.Add(time.Minute)
	require.Nil(t, observe(at, 4, true))
	first := observe(at, 4, false)
	require.NotNil(t, first)
	require.Equal(t, 20, first.Tier)
	require.Equal(t, first, observe(at, 4, false))
	require.Equal(t, 1, samples.calls)
	require.Equal(t, 5, observe(at.Add(15*time.Second), 1, false).Tier)
	require.Zero(t, observe(at.Add(2*time.Minute), 10, false).Tier)
	require.Equal(t, 30, observe(at.Add(3*time.Minute), 6, false).Tier)
	require.Zero(t, observe(at.Add(210*time.Second), 6, true).Tier)
	// A fresh observation may recover the estimate, but the disarmed 30
	// minute tier cannot create a second inbox event.
	same := observe(at.Add(220*time.Second), 6, false)
	require.Zero(t, same.Tier)
	require.Equal(t, 30, same.LastTier)
	require.Equal(t, 5, observe(at.Add(230*time.Second), 1, false).Tier)
	require.Zero(t, observe(at.Add(4*time.Minute), 0, false).Tier)
	require.Zero(t, mail.calls)
	require.Empty(t, repo.state.Deliveries)
}

type unitHealthGate struct{}

func (unitHealthGate) claim(context.Context, int64, AccountCapabilityRequest) error { return nil }
func (unitHealthGate) preview(context.Context, int64, int64, *AccountCapabilityReport) error {
	return nil
}
func (unitHealthGate) finish(string, accountCapabilityResult) error { return nil }
func TestWalletHealthRetest(t *testing.T) {
	s, a, up := capabilityFixture()
	a.Status = StatusActive
	a.Schedulable = true
	require.Empty(t, healthRetestModel(a))
	a.Status = StatusError
	model := healthRetestModel(a)
	require.NotEmpty(t, model)
	report, err := s.AccountCapabilityStatus(t.Context(), 1, model)
	require.NoError(t, err)
	in := AccountCapabilityRequest{ModelID: model, Protocol: report.Protocol, RouteID: report.RouteID, Capability: "health", ConfirmMaxTurns: 1}
	_, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.Error(t, err)
	in.ConfirmCost = true
	a.Status = StatusActive
	_, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.Error(t, err)
	a.Status = StatusError
	_, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.ErrorIs(t, err, errRetestDown)
	s.healthGate = unitHealthGate{}
	require.Zero(t, up.calls.Load())
	up.handle = func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		prompt := gjson.GetBytes(body, "input.0.content.0.text").Str
		require.NotEmpty(t, prompt)
		return newJSONResponse(200, capabilityText(strings.Fields(prompt)[len(strings.Fields(prompt))-1])), nil
	}
	report, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.NoError(t, err)
	require.Equal(t, "passed", report.Health.Status)
	require.Equal(t, StatusError, a.Status)
	_, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.Error(t, err)
	require.Equal(t, int32(1), up.calls.Load())
	up.handle = func(*http.Request) (*http.Response, error) {
		return newJSONResponse(http.StatusGatewayTimeout, ""), nil
	}
	report, err = s.AccountCapabilityStatus(context.Background(), 2, model)
	require.NoError(t, err)
	in.RouteID = report.RouteID
	report, err = s.CheckAccountCapability(t.Context(), 2, in)
	require.NoError(t, err)
	require.True(t, report.Health.TimedOut)
}

func TestWalletObservationGuard(t *testing.T) {
	now := time.Now().UTC()
	a := overviewTestAccount(1, "example", "https://fixture.invalid")
	ident := AccountWalletIdentity(a)
	for _, test := range []struct {
		remaining int
		probe     bool
		want      string
	}{
		{1, false, "sudden_drop"}, {45, false, "recharged"}, {12, true, "querying"}, {12, false, ""},
	} {
		samples := runwaySamples(1, ident, now, 11)
		value := strconv.Itoa(test.remaining)
		samples[11].Remaining = value
		// A completed daily key observation is independent of the wallet's
		// measured pace, even after an abrupt drop or refill.
		daily := &WalletDailyUsage{Scope: "business_key", Unit: "USD", Timezone: walletDailyTimezone, TimezoneConfirmed: true,
			Days: []WalletUsageDay{{Date: now.In(walletDailyLocation).AddDate(0, 0, -1).Format(time.DateOnly), ActualCost: "0"}}}
		in := walletOverviewInput{Now: now, Accounts: []*Account{a}, Snapshots: []AccountWalletSnapshot{
			{AccountID: 1, Identity: ident, InFlight: test.probe, Value: AccountWallet{CheckedAt: &now, Status: "ready", Unit: "USD", Remaining: value, DailyUsage: daily}},
		}, Samples: map[int64][]WalletBalanceSample{1: samples}}
		plain := BuildWalletOverview(in)
		require.Len(t, plain.Rows, 1)
		require.Nil(t, plain.Rows[0].DailyUsage)
		in.daily = dailyCoverage([]Account{*a}, in.Registry)
		result := BuildWalletOverview(in)
		require.Len(t, result.Rows, 1)
		row := result.Rows[0]
		if test.probe {
			require.Nil(t, row.DailyUsage)
		} else {
			require.NotNil(t, row.DailyUsage)
			require.True(t, row.DailyUsage.Usable)
			require.Equal(t, daily.Days, row.DailyUsage.Days)
		}
		row.DailyUsage = nil
		require.Equal(t, plain.Rows[0], row)
		require.Equal(t, test.want, row.Observation)
		if test.want != "" {
			require.Nil(t, row.HoursRemaining)
			require.Zero(t, row.RunwayTier)
		} else {
			require.Equal(t, 60, row.RunwayTier)
		}
	}
}

func TestWalletRefillWithoutHistory(t *testing.T) {
	m, repo, snap, mail := managedWalletFixture(t)
	ctx := t.Context()
	enabled := true
	input := WalletSettingsInput{Name: "fixture", Provider: "sub", RepresentativeID: 1, Members: []int64{1, 2}, ConfirmShared: true, RunwayInbox: &enabled}
	w, err := m.Save(ctx, 1, 1, input)
	require.NoError(t, err)
	hist := &runwayHistory{}
	m.Samples = hist
	now := time.Now().UTC().Add(-time.Second)
	w.UpdatedAt = now.Add(-time.Hour)
	repo.state.Profiles[w.ID] = w
	update := func(at time.Time, value string) {
		snap.row.Value.CheckedAt = &at
		snap.row.Value.LastAttemptAt = &at
		snap.row.Value.Remaining = value
	}
	update(now, "4")
	hist.samples = runwaySamples(1, snap.row.Identity, now, 11)
	for i := range hist.samples {
		hist.samples[i].Remaining = strconv.Itoa(15 - i)
	}
	m.Tick(ctx)
	m.Tick(ctx)
	current := repo.state.Profiles[w.ID].Runway
	require.NotNil(t, current)
	require.Equal(t, 20, current.Tier)
	require.Equal(t, 1, hist.calls)
	require.Zero(t, mail.calls)
	update(time.Now().UTC(), "400")
	m.Tick(ctx)
	m.Tick(ctx)
	current = repo.state.Profiles[w.ID].Runway
	require.Zero(t, current.Tier)
	require.Equal(t, "400", current.Remaining)
	require.Equal(t, 1, hist.calls)
	at := time.Now().UTC()
	update(at, "4")
	m.Tick(ctx)
	m.Tick(ctx)
	require.Equal(t, 2, hist.calls)
	retry := func(after time.Duration) {
		state, _ := repo.Read(ctx)
		wallet := state.Profiles[w.ID]
		m.updateRunwayInbox(ctx, state, wallet, m.observation(ctx, state, wallet), at.Add(after))
	}
	retry(30 * time.Second)
	require.Equal(t, 2, hist.calls)
	retry(61 * time.Second)
	retry(2 * time.Minute)
	require.Equal(t, 3, hist.calls)
	require.Zero(t, repo.state.Profiles[w.ID].Runway.Tier)
}
func TestWalletPreferencePreservesMail(t *testing.T) {
	m, repo, snap, _ := managedWalletFixture(t)
	ctx := t.Context()
	in := WalletSettingsInput{Name: "fixture", Provider: "sub", RepresentativeID: 1, Members: []int64{1}, Alert: WalletAlertRule{Enabled: true, Threshold: "100", Unit: "USD", Recipients: []string{"mock@example.invalid"}, NotifyRecovery: true}}
	w, err := m.Save(ctx, 1, 1, in)
	require.NoError(t, err)
	at := time.Now().UTC()
	snap.row.Value.CheckedAt = &at
	snap.row.Value.LastAttemptAt = &at
	require.NoError(t, m.observe(ctx, w, m.observation(ctx, repo.state, w), w.Alert.Recipients, at))
	require.Len(t, repo.state.Deliveries, 1)
	for _, d := range repo.state.Deliveries {
		require.Equal(t, "pending", d.Status)
	}
	for _, delivery := range repo.state.Deliveries {
		retry := delivery
		retry.ID = "retry"
		retry.Status = "retry"
		repo.state.Deliveries[retry.ID] = retry
		break
	}
	yes := true
	in.ID = w.ID
	in.Revision = w.Revision
	in.RunwayInbox = &yes
	w, err = m.Save(ctx, 1, 1, in)
	require.NoError(t, err)
	state, err := repo.Read(ctx)
	require.NoError(t, err)
	require.Len(t, state.Deliveries, 2)
	for _, d := range state.Deliveries {
		want := "pending"
		if d.ID == "retry" {
			want = "retry"
		}
		require.Equal(t, want, d.Status)
		require.True(t, deliveryStillCurrent(w, d))
	}
}

type failedHealthReceipt struct{ unitHealthGate }

func (failedHealthReceipt) finish(string, accountCapabilityResult) error { return errRetestDown }

func TestWalletHealthMissingReceiptNeverPublishesSuccess(t *testing.T) {
	s, a, up := capabilityFixture()
	a.Status, a.Schedulable = StatusError, true
	s.healthGate = failedHealthReceipt{}
	model := healthRetestModel(a)
	preview, err := s.HealthRetestPreview(t.Context(), 1, model, 1)
	require.NoError(t, err)
	require.Zero(t, up.calls.Load())
	up.handle = func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		parts := strings.Fields(gjson.GetBytes(body, "input.0.content.0.text").Str)
		return newJSONResponse(200, capabilityText(parts[len(parts)-1])), nil
	}
	in := AccountCapabilityRequest{OperatorID: 1, ModelID: model, Protocol: preview.Protocol, RouteID: preview.RouteID,
		Capability: "health", ConfirmCost: true, ConfirmMaxTurns: 1}
	_, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.Error(t, err)
	after, err := s.HealthRetestPreview(t.Context(), 1, model, 1)
	require.NoError(t, err)
	require.NotNil(t, after.Health)
	require.Equal(t, "unknown", after.Health.Status)
	_, err = s.CheckAccountCapability(t.Context(), 1, in)
	require.Error(t, err)
	require.Equal(t, int32(1), up.calls.Load())
	require.Equal(t, StatusError, a.Status)
	require.True(t, a.Schedulable)
}
