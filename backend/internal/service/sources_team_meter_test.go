//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestTeamTokenCountEvidence(t *testing.T) {
	for _, tc := range []struct {
		body   string
		output int64
		valid  bool
	}{
		{`{"input_tokens":9,"output_tokens":5,"total_tokens":14}`, 5, true},
		{`{"input_tokens":9,"output_tokens":5,"total_tokens":17,"output_tokens_details":{"reasoning_tokens":3}}`, 8, true},
		{`{"prompt_tokens":9,"completion_tokens":5,"total_tokens":14,"completion_tokens_details":{"reasoning_tokens":3}}`, 5, true},
		{`{"prompt_tokens":9,"completion_tokens":5,"total_tokens":17,"completion_tokens_details":{"reasoning_tokens":3}}`, 8, true},
		{`{"prompt_tokens":9,"completion_tokens":5}`, 5, true},
		{`{"input_tokens":0,"output_tokens":0,"total_tokens":0}`, 0, true},
		{`{"input_tokens":5,"output_tokens":0,"total_tokens":5}`, 0, true},
		{`{"input_tokens":9,"output_tokens":5,"total_tokens":13}`, 0, false},
		{`{"input_tokens":9,"output_tokens":5,"total_tokens":16,"output_tokens_details":{"reasoning_tokens":3}}`, 0, false},
		{`{"input_tokens":9,"output_tokens":5,"completion_tokens":3,"total_tokens":14}`, 0, false},
		{`{"input_tokens":9,"output_tokens":"5"}`, 0, false},
		{`{"input_tokens":9,"output_tokens":-1}`, 0, false},
		{`{"input_tokens":9,"output_tokens":0,"total_tokens":10}`, 0, false},
		{`{"input_tokens":0,"output_tokens":0,"total_tokens":0,"output_tokens_details":{"reasoning_tokens":3}}`, 0, false},
	} {
		_, output, valid := teamTokenCounts(gjson.Parse(tc.body))
		require.Equal(t, tc.valid, valid, tc.body)
		if valid {
			require.Equal(t, tc.output, output)
		}
	}
}
