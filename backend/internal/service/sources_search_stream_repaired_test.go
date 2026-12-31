//go:build unit

package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestSourcesUsageEvidenceCombinedRepairedTerminal(t *testing.T) {
	end := managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchItem, managedSearchMessage))
	// A single newline ends the data line, never the enclosing SSE event.
	joined := `data: {"type":"response.in_progress"}` + strings.TrimSuffix(strings.TrimPrefix(end, "data: "), "\n")
	prefix := managedSearchEvent("response.in_progress", `"response":{`+managedSearchUsage+`}`) + chatText
	for _, tc := range []struct {
		name, tail string
	}{
		{"two documents", joined},
		{"truncated document", strings.TrimSuffix(end, "}\n\n") + "\n\n"},
	} {
		for _, pass := range []bool{false, true} {
			for _, interval := range []int{0, 5} {
				t.Run(fmt.Sprintf("%s/pass=%t/interval=%d", tc.name, pass, interval), func(t *testing.T) {
					wire := prefix + tc.tail
					body := []byte(fmt.Sprintf(managedSearchRequest, true))
					c := newOpenAIRejectedFieldTestContext(body)
					account := newOpenAIRejectedFieldTestAccount()
					account.Extra["openai_passthrough"] = pass
					up := &httpUpstreamRecorder{resp: evidenceSSE(wire)}
					s := newOpenAIRejectedFieldTestService(up)
					s.cfg.Gateway.StreamDataIntervalTimeout = interval
					result, err := s.Forward(t.Context(), c, account, body)
					require.NoError(t, err)
					require.Len(t, up.bodies, 1)
					require.NotNil(t, result)
					require.Equal(t, 7, result.Usage.InputTokens)
					require.Equal(t, 1, result.Usage.OutputTokens)
					facts := recordOpenAIStreamUsage(t, account, result)
					checkManagedSearch(t, result.managedSearch, true, -1)
					require.Empty(t, facts.TerminalEvent)
					require.False(t, facts.TerminalUsage)
				})
			}
		}
	}
	for _, pass := range []bool{false, true} {
		t.Run(fmt.Sprintf("stored/pass=%t", pass), func(t *testing.T) {
			e := priceManagedSearch(t, pass, true, evidenceSSE(prefix+joined), false)
			checkManagedSearch(t, e.ManagedSearch, true, -1)
			require.True(t, e.StreamUsage.CumulativeUsage)
			require.False(t, e.StreamUsage.TerminalUsage)
			require.Empty(t, e.StreamUsage.TerminalEvent)
		})
	}
	t.Run("buffered", func(t *testing.T) {
		body := []byte(fmt.Sprintf(managedSearchRequest, false))
		c := newOpenAIRejectedFieldTestContext(body)
		search := beginManagedSearch(c, body)
		observeBufferedResponses(t.Context(), nil, upstreamResponseModelObserverFromContext(c), nil, []byte(prefix+joined))
		checkManagedSearch(t, search.evidence(), true, -1)
	})
}

func TestSourcesUsageEvidenceCombinedToolAdapter(t *testing.T) {
	end := managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchItem, managedSearchMessage))
	// The adapter rewrites both event names and separators. Its output may
	// look complete even though the input ended after just one newline.
	joined := `data: {"type":"response.in_progress"}` + strings.TrimSuffix(strings.TrimPrefix(end, "data: "), "\n")
	for _, stream := range []bool{false, true} {
		for _, pass := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/pass=%t", stream, pass), func(t *testing.T) {
				resp := evidenceSSE(chatText + joined)
				resp.Body = newResponsesClientToolStreamBody(resp.Body, apicompat.ResponsesClientToolMapping{
					CustomTools: map[string]bool{"fixture": true},
				}, defaultMaxLineSize, nil)
				e := priceManagedSearch(t, pass, stream, resp, false)
				checkManagedSearch(t, e.ManagedSearch, true, -1)
			})
		}
	}
}
