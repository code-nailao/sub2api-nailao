package repository

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWalletDailyUsageSnapshotEncoding(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	legacy := service.AccountWallet{Status: "ready", Remaining: "0", Unit: "USD", CheckedAt: &now}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	var read service.AccountWallet
	require.NoError(t, unmarshalWalletSnapshot(raw, &read))
	require.Equal(t, legacy, read)

	value := legacy
	value.DailyUsage = &service.WalletDailyUsage{Scope: "business_key", Unit: "USD", Timezone: "Asia/Shanghai", Days: []service.WalletUsageDay{{Date: "2026-04-30", ActualCost: "0.1234567890123456789"}}}
	persisted, err := marshalWalletSnapshot(value)
	require.NoError(t, err)
	require.NoError(t, unmarshalWalletSnapshot(persisted, &read))
	require.Equal(t, value, read)
	var oldReader service.AccountWallet
	require.NoError(t, json.Unmarshal(persisted, &oldReader))
	require.Equal(t, legacy, oldReader)
	visible, err := json.Marshal(read)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), string(visible))

	require.NoError(t, unmarshalWalletSnapshot([]byte(`{"status":"ready","remaining":"0","daily_usage":{"days":false}}`), &read))
	require.Equal(t, "ready", read.Status)
	require.Equal(t, "0", read.Remaining)
	require.Nil(t, read.DailyUsage)
}
