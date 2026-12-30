package usagestats

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestRevisionIsScopedAndStable(t *testing.T) {
	seal := func(user int64, matches RequestAliases, ids ...int64) string {
		f := UsageLogFilters{UserID: user, PersonalRequestID: "fixture", RequestAliases: matches, RequestMatch: &RequestMatchState{}}
		f.SealRequestMatches(ids)
		return f.RequestMatch.Revision
	}
	v := seal(7, RequestAliases{2: "gateway"}, 1, 2)
	require.Len(t, v, 64)
	require.Equal(t, v, seal(7, RequestAliases{2: "gateway", 42: "response"}, 1, 2))
	require.NotEqual(t, v, seal(7, nil, 1))
	require.NotEqual(t, v, seal(7, RequestAliases{2: "message"}, 1, 2))
	require.NotEqual(t, v, seal(7, RequestAliases{2: "gateway"}, 2, 1))
	require.NotEqual(t, v, seal(8, RequestAliases{2: "gateway"}, 1, 2))
}
