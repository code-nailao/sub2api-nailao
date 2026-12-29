package dto

import (
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestDeepSeekCustomerReceiptHidesSupplier(t *testing.T) {
	snapshot := &service.UsageBillingSnapshot{Version: 1, ChargeKind: "deepseek_tools", DeepSeekTools: &service.DeepSeekToolUsage{SearchCount: 1, FetchCount: 2, SearchPrice: .006, FetchPrice: .006, SupplierAccountID: 7181, SupplierSearchPrice: .005, SupplierFetchPrice: .005}}
	wire, err := json.Marshal(usageBillingSnapshotForUser(snapshot))
	require.NoError(t, err)
	require.NotContains(t, string(wire), "supplier")
	require.NotContains(t, string(wire), "7181")
	require.NotContains(t, string(wire), "0.005")
	require.Contains(t, string(wire), `"fetch_count":2`)
	require.Contains(t, string(wire), `"search_price_per_call":0.006`)
}

func TestDeepSeekCustomerReceiptShowsStandaloneToolUnits(t *testing.T) {
	snapshot := &service.UsageBillingSnapshot{Version: 1, ChargeKind: "deepseek_tools", DeepSeekTools: &service.DeepSeekToolUsage{SearchPrice: .006, FetchPrice: .006, ASRSeconds: 62, ASRPricePerHour: .36, SupplierAccountID: 7181, SupplierASRPricePerHour: .2, Standalone: true}}
	wire, err := json.Marshal(usageBillingSnapshotForUser(snapshot))
	require.NoError(t, err)
	require.Contains(t, string(wire), `"asr_seconds":62`)
	require.Contains(t, string(wire), `"asr_price_per_hour":0.36`)
	require.NotContains(t, string(wire), "ocr_")
	require.NotContains(t, string(wire), "tts_")
	require.NotContains(t, string(wire), "supplier")
	require.NotContains(t, string(wire), "0.2")
}

func TestDeepSeekCustomerReceiptUsesFrozenToolRate(t *testing.T) {
	rate := .5
	snapshot := &service.UsageBillingSnapshot{Version: 1, ChargeKind: "deepseek_tools", DeepSeekTools: &service.DeepSeekToolUsage{
		SearchCount: 2, FetchCount: 1, SearchPrice: .006, FetchPrice: .004, RateMultiplier: &rate, SupplierSearchPrice: .005, SupplierAccountID: 12,
	}}
	wire, err := json.Marshal(usageBillingSnapshotForUser(snapshot))
	require.NoError(t, err)
	require.Contains(t, string(wire), `"actual_cost":0.008`)
	require.Contains(t, string(wire), `"rate_multiplier":0.5`)
	require.NotContains(t, string(wire), "supplier")
}

func TestDeepSeekUsageUserContract(t *testing.T) {
	rate, base, actual := .375, 1.005, .00037688
	u := &service.DeepSeekToolUsage{Standalone: true, SearchCount: 1, SearchPricePer1K: &base, FetchPricePer1K: &base, RateMultiplier: &rate, ActualCost: &actual,
		SupplierAccountID: 12, SupplierSearchPrice: .123, SupplierFetchPrice: .321}
	row := &service.UsageLog{AccountID: 12, Model: "deepseek-tools-search", BillingSnapshot: &service.UsageBillingSnapshot{Version: 1, ChargeKind: "deepseek_tools", DeepSeekTools: u}}
	raw, err := json.Marshal(UsageLogFromService(row))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"account_id":12`, "top-level account_id is part of the existing API")
	require.Contains(t, string(raw), `"search_price_per_1k":1.005`)
	require.Contains(t, string(raw), `"actual_cost":0.00037688`)
	for _, name := range []string{"supplier_", "account_stats_cost", "account_rate_multiplier", `"account":`, "upstream_model"} {
		require.NotContains(t, string(raw), name)
	}
	raw, err = json.Marshal(UsageLogFromServiceAdmin(row))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"supplier_search_price_per_call":0.123`)
}
