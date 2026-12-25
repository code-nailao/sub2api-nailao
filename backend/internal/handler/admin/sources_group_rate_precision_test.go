//go:build unit

package admin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupRatePrecisionJSON(t *testing.T) {
	for _, tc := range []struct {
		literal string
		valid   bool
	}{
		{"0.0001", true}, {"0.3333", true}, {"0.375000", true}, {"1e-4", true}, {"999999.9999000", true},
		{"0", false}, {"-1", false}, {"0.00001", false}, {"1.00001", false}, {"1.00000000000000000001", false}, {"999999.99991", false}, {"1000000", false},
	} {
		for _, input := range []struct {
			target any
			wire   string
		}{
			{&CreateGroupRequest{}, `{"rate_multiplier":` + tc.literal + `}`},
			{&UpdateGroupRequest{}, `{"rate_multiplier":` + tc.literal + `}`},
			{&UpdateUserRequest{}, `{"group_rates":{"7":null,"8":` + tc.literal + `}}`},
			{&BatchSetGroupRateMultipliersRequest{}, `{"entries":[{"user_id":1,"rate_multiplier":1},{"user_id":2,"rate_multiplier":` + tc.literal + `}]}`},
		} {
			err := json.Unmarshal([]byte(input.wire), input.target)
			require.Equal(t, tc.valid, err == nil, "%s %v", input.wire, err)
		}
	}
	var req UpdateUserRequest
	require.NoError(t, json.Unmarshal([]byte(`{"group_rates":{"7":null}}`), &req))
	require.Contains(t, req.GroupRates, int64(7))
	require.Nil(t, req.GroupRates[7])
}
