package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func TestWalletDailyUsageNativeResponseAndPrecision(t *testing.T) {
	// Use the same DTO as GatewayHandler.Usage, including its unconfirmed timezone.
	start := time.Date(2026, 4, 30, 16, 0, 0, 0, time.UTC)
	body, err := json.Marshal(map[string]any{
		"mode": "unrestricted", "isValid": true, "unit": "USD", "balance": 0,
		"daily_usage": []usagestats.APIKeyDailyUsagePoint{
			{Date: "2026-05-01", ActualCost: 1},
			{Date: "2026-04-30", Cost: 1, ActualCost: 0.25},
			{Date: "2026-04-23", ActualCost: 0},
		},
	})
	require.NoError(t, err)
	usage := parseWalletDailyUsage(body, start, "business_key")
	require.NotNil(t, usage)
	require.False(t, usage.TimezoneConfirmed)
	require.Equal(t, []WalletUsageDay{{"2026-04-23", "0"}, {"2026-04-30", "0.25"}}, usage.Days)
	// One instant earlier the last bucket is still open, even if the response arrives later.
	usage = parseWalletDailyUsage(body, start.Add(-time.Nanosecond), "business_key")
	require.Equal(t, []WalletUsageDay{{"2026-04-23", "0"}}, usage.Days)

	usage = parseWalletDailyUsage([]byte(`{"daily_usage_timezone":"Asia/Shanghai","daily_usage":[
		{"date":"2026-04-30","actual_cost":0.12345678901234567890123456789},
		{"date":"2026-04-29","actual_cost":"1e-12"},
		{"date":"2026-04-22","actual_cost":1},
		{"date":"2026-05-02","actual_cost":1}]}`), start, "business_key")
	require.True(t, usage.TimezoneConfirmed)
	require.Equal(t, []WalletUsageDay{{"2026-04-29", "0.000000000001"}, {"2026-04-30", "0.12345678901234567890123456789"}}, usage.Days)
}

func TestWalletDailyUsageOptionalFailuresPreserveBalance(t *testing.T) {
	start := time.Date(2026, 4, 30, 16, 0, 0, 0, time.UTC)
	for _, series := range []string{
		`null`, `[]`, `{}`, `[false]`,
		`[{"date":"2026-05-01","actual_cost":1}]`,
		`[{"date":"2026-04-31","actual_cost":1}]`,
		`[{"date":"2026-04-30","cost":1}]`,
		`[{"date":"2026-04-30","actual_cost":null}]`,
		`[{"date":"2026-04-30","actual_cost":-1}]`,
		`[{"date":"2026-04-30","actual_cost":1e99999999}]`,
		`[{"date":"2026-04-30","actual_cost":"nan"}]`,
		`[{"date":"2026-04-30","actual_cost":1,"unit":"CNY"}]`,
		`[{"date":"2026-04-30","actual_cost":1,"timezone":"UTC"}]`,
		`[{"date":"2026-04-30","actual_cost":1},{"date":"2026-04-30","actual_cost":1}]`,
	} {
		raw := []byte(`{"mode":"unrestricted","isValid":true,"unit":"USD","balance":0,"daily_usage":` + series + `}`)
		require.Equal(t, "ready", parseAccountWallet(raw, start).Status)
		require.Nil(t, parseWalletDailyUsage(raw, start, "business_key"), series)
	}
}

func TestWalletDailyUsageSinglePersistedFetch(t *testing.T) {
	yesterday := time.Now().In(walletDailyLocation).AddDate(0, 0, -1).Format(time.DateOnly)
	calls := 0
	reader, a := walletFixture(walletTransport{call: func(req *http.Request, _ string, _ int64) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/v1/usage", req.URL.Path)
		require.Equal(t, "9", req.URL.Query().Get("days"))
		require.Equal(t, "Asia/Shanghai", req.URL.Query().Get("timezone"))
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		return walletResponse(fmt.Sprintf(`{"mode":"unrestricted","isValid":true,"balance":0,"unit":"USD",
			"daily_usage":[{"date":%q,"actual_cost":"0.1234567890123456789","timezone":"Asia/Shanghai","extra":"ignore"}]}`, yesterday)), nil
	}})
	t.Cleanup(reader.Stop)
	store := &walletSnapshotFixture{}
	reader.store, reader.accounts = store, &walletAccountFixture{account: a}
	v := reader.Read(t.Context(), a, true)
	require.Equal(t, "ready", v.Status)
	require.NotNil(t, store.row.Value.DailyUsage)
	require.True(t, store.row.Value.DailyUsage.TimezoneConfirmed)
	require.Equal(t, "business_key", store.row.Value.DailyUsage.Scope)
	require.Equal(t, "0.1234567890123456789", store.row.Value.DailyUsage.Days[0].ActualCost)
	visible, err := json.Marshal(reader.Read(t.Context(), a, false))
	require.NoError(t, err)
	require.NotContains(t, string(visible), "daily_usage")
	require.Equal(t, 1, calls)
}

func TestWalletDailyUsageOverviewCoverage(t *testing.T) {
	now := time.Date(2026, 5, 1, 2, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, scope string
		usable      bool
	}{
		{"single", "business_key", true}, {"native", "business_key", false},
		{"shared", "shared", false}, {"hidden member", "shared", false},
		{"dedicated", "query_key", false}, {"custom URL", "unverified", false},
		{"same key", "unverified", false}, {"header", "unverified", false},
		{"alternate auth", "unverified", false},
		{"stale", "", false}, {"rotated", "", false}, {"candidate", "", false},
		{"damaged", "", false}, {"portal", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := overviewTestAccount(1, "first", "https://first.example")
			other := overviewTestAccount(2, "second", "https://second.example")
			profile := ManagedWallet{ID: "fixture", Provider: "sub", RepresentativeID: a.ID}
			registry := WalletRegistry{}
			registry.Initialize()
			if tc.name == "dedicated" || tc.name == "custom URL" {
				config := map[string]any{"url": "https://alternate.example"}
				if tc.name == "dedicated" {
					config[walletQueryKeyField] = "fixture"
				}
				a.Extra = map[string]any{AccountWalletConfigExtraKey: config}
			}
			if tc.name == "alternate auth" {
				a.Credentials[openAIAuthModeCredentialKey] = OpenAIAuthModeAgentIdentity
			}
			if tc.name == "header" {
				a.Credentials[credKeyHeaderOverrideEnabled] = true
				a.Credentials[credKeyHeaderOverrides] = map[string]any{"X-Fixture": "fixture"}
			}
			if tc.name == "portal" {
				profile.Provider = "new"
			}
			if tc.name != "candidate" {
				registry.Profiles[profile.ID] = profile
				registry.Members[a.ID] = WalletMember{WalletID: profile.ID, Identity: AccountWalletIdentity(a)}
			} else {
				other.Credentials["base_url"] = accountWalletCallURL(a)
			}
			if tc.name == "shared" || tc.name == "hidden member" {
				registry.Members[other.ID] = WalletMember{WalletID: profile.ID, Identity: AccountWalletIdentity(other)}
			}
			accounts := []Account{*a}
			if tc.name == "shared" || tc.name == "same key" || tc.name == "candidate" {
				accounts = append(accounts, *other)
			}
			stored := &WalletDailyUsage{Unit: "USD", Timezone: walletDailyTimezone, TimezoneConfirmed: tc.name != "native",
				Scope: "business_key", Usable: true, Days: []WalletUsageDay{{"2026-04-30", "0.01"}}}
			snap := AccountWalletSnapshot{AccountID: a.ID, Identity: AccountWalletIdentity(a),
				Value: AccountWallet{Status: "ready", Remaining: "0", Unit: "USD", CheckedAt: &now, DailyUsage: stored}}
			if tc.name == "stale" {
				snap.Value.Stale = true
			}
			if tc.name == "rotated" {
				snap.Identity = "obsolete"
			}
			if tc.name == "damaged" {
				stored.Days[0].ActualCost = strings.Repeat("x", 130)
			}
			in := walletOverviewInput{Now: now, Registry: registry, Snapshots: []AccountWalletSnapshot{snap}, daily: dailyCoverage(accounts, registry)}
			for i := range accounts {
				in.Accounts = append(in.Accounts, &accounts[i])
			}
			rows := BuildWalletOverview(in).Rows
			require.NotEmpty(t, rows)
			var got *WalletDailyUsage
			for _, row := range rows {
				if row.DailyUsage != nil {
					require.Nil(t, got)
					got = row.DailyUsage
				}
			}
			if tc.scope == "" {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, tc.scope, got.Scope)
			require.Equal(t, tc.usable, got.Usable)
		})
	}
}
