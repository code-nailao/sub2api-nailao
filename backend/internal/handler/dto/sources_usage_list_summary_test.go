package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func TestUsageListSummaryNeverFallsBackToFullAssociations(t *testing.T) {
	// A future repository may supply full records. Even missing labels must
	// not expose the old nested objects in either compact projection.
	full := UsageLog{
		UserID: 1, APIKeyID: 2, AccountID: 3, GroupID: new(int64(4)), SubscriptionID: new(int64(5)),
		User: &User{Email: "hidden-user"}, APIKey: &APIKey{Key: "hidden-key"},
		Group: &Group{Name: "hidden-group"}, Subscription: &UserSubscription{ID: 5},
		RequestMatch: "billing", RequestID: "fixture", Model: "display",
	}
	admin := AdminUsageLog{UsageLog: full, Account: &AccountSummary{Name: "hidden-account"}}
	view := &usagestats.UsageListSummary{}
	for _, items := range []any{PersonalUsageList([]UsageLog{full}, view), AdminUsageList([]AdminUsageLog{admin}, view)} {
		raw, err := json.Marshal(items)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "hidden-")
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(raw, &rows))
		require.Len(t, rows, 1)
		require.Equal(t, "billing", rows[0]["request_match"])
		require.Equal(t, "fixture", rows[0]["request_id"])
		require.EqualValues(t, 5, rows[0]["subscription_id"])
		for _, field := range []string{"user", "api_key", "group", "account", "subscription"} {
			require.NotContains(t, rows[0], field)
		}
	}
	require.Equal(t, []UsageLog{full}, PersonalUsageList([]UsageLog{full}, nil))
	require.Equal(t, []AdminUsageLog{admin}, AdminUsageList([]AdminUsageLog{admin}, nil))
}
