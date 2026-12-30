package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageRequestMatchOnlyExplainsEvidence(t *testing.T) {
	type filters = usagestats.UsageLogFilters
	stored := &service.UsageLog{ID: 8, APIKey: &service.APIKey{Key: "private-credential", Name: "label"}}
	for _, tt := range []struct {
		term string
		f    filters
		want string
	}{
		{"msg_fixture", filters{PersonalRequestID: "msg_fixture"}, "billing"},
		{"resp_fixture", filters{RequestLookup: "resp_fixture"}, "billing"},
		{"client:msg_fixture", filters{RequestPrefix: "msg_fixt"}, "client"},
		{"local:msg_fixture", filters{PersonalRequestID: "msg_fixture"}, "gateway"},
		{"local:msg_fixture", filters{RequestLookup: "local:msg_fixture"}, "billing"},
		{"client:msg_fixture", filters{RequestPrefix: "msgXfixt"}, ""},
		{"local:msg_fixture", filters{RequestLookup: "msg_fixt"}, ""},
		{"other", filters{RequestLookup: "known", RequestAliases: usagestats.RequestAliases{8: "message"}}, "message"},
		{"other", filters{PersonalRequestID: "known", RequestAliases: usagestats.RequestAliases{8: "response"}}, "response"},
		{"other", filters{PersonalRequestID: "known", RequestAliases: usagestats.RequestAliases{8: "attempt"}}, ""},
		{"other", filters{RequestLookup: "known", RequestAliases: usagestats.RequestAliases{8: "unknown-source"}}, ""},
		{"other", filters{RequestLookup: "known", RequestAliases: usagestats.RequestAliases{7: "gateway"}}, ""},
		{"other", filters{UsageLogID: 8}, "row"},
		{"other", filters{UsageLogID: 7}, ""},
		{"other", filters{RequestID: "other"}, "billing"},
		{"sk-rejected", filters{RequestLookup: "other"}, ""},
	} {
		stored.RequestID = tt.term
		item := UsageLogFromService(stored)
		item.ApplyRequestMatch(tt.f, nil)
		require.Equal(t, tt.want, item.RequestMatch, tt.term)
		body, err := json.Marshal(item)
		require.NoError(t, err)
		require.NotContains(t, string(body), "private-credential")
		require.NotContains(t, string(body), "sk-rejected")
		require.NotContains(t, string(body), "unknown-source")
		require.Equal(t, "private-credential", stored.APIKey.Key)
		if tt.want == "" {
			require.NotContains(t, string(body), "request_match")
		}
	}
	item := UsageLogFromService(stored)
	item.ApplyRequestMatch(filters{}, nil)
	body, err := json.Marshal(item)
	require.NoError(t, err)
	require.NotContains(t, string(body), "request_match")
}
