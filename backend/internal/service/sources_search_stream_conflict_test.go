//go:build unit

package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/stretchr/testify/require"
)

// The original reader may still deliver and price an unterminated JSON
// document. Only observations made at a trustworthy boundary can certify it.
func TestSourcesUsageEvidenceCombinedResponses(t *testing.T) {
	progress := managedSearchEvent("response.in_progress", `"response":{`+managedSearchUsage+`}`)
	text := managedSearchEvent("response.output_text.delta", `"delta":"private-marker"`)
	end := managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchItem, managedSearchMessage))
	line := strings.TrimRight(end, "\n")
	for _, tc := range []struct {
		name, wire, reason string
		count              int
	}{
		{"complete", end, "completed", 1},
		{"complete CRLF", line + "\r\n\r\n", "completed", 1},
		{"repeat same final", end + end, "completed", 1},
		{"unterminated", line, "eof", -1},
		{"single newline", line + "\n", "eof", -1},
		{"single CRLF", line + "\r\n", "eof", -1},
		{"duplicate event name", "event: response.completed\nevent: response.completed\n" + end, "eof", -1},
		{"duplicate data", line + "\n" + end, "eof", -1},
		{"duplicate empty name", "event: message\nevent: response.completed\n" + end, "eof", -1},
		{"duplicate member", strings.Replace(end, `"status":"completed"`, `"status":"completed","status":"completed"`, 1), "eof", -1},
		{"invalid type", "event: response.completed\n" + strings.Replace(end, `"type":"response.completed"`, `"type":null`, 1), "eof", -1},
		{"explicit failure", "event: response.failed\n" + end + "data: [DONE]\n\n", "failed", -1},
		{"failed then repeated header", "event: response.failed\nevent: response.completed\n" + end + "data: [DONE]\n\n", "failed", -1},
		{"earlier embedded error", managedSearchEvent("response.in_progress", `"error":{"message":"private-marker"}`) + end + "data: [DONE]\n\n", "failed", -1},
	} {
		for _, stream := range []bool{true, false} {
			for _, pass := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/stream=%t/pass=%t", tc.name, stream, pass), func(t *testing.T) {
					e := priceManagedSearch(t, pass, stream, evidenceSSE(progress+text+tc.wire), false)
					if stream {
						require.Equal(t, tc.reason, e.StreamUsage.EndReason)
						require.True(t, e.StreamUsage.CumulativeUsage)
						if tc.reason == "eof" {
							require.Empty(t, e.StreamUsage.TerminalEvent)
							require.False(t, e.StreamUsage.TerminalUsage)
						}
					}
					checkManagedSearch(t, e.ManagedSearch, true, tc.count)
				})
			}
		}
	}
}

func TestSourcesUsageEvidenceCombinedTimedBuffer(t *testing.T) {
	defer timing.Register(func(timing.Snapshot) {})()
	ctx, recorder := timing.Start(t.Context())
	require.NotNil(t, recorder)
	end := managedSearchEvent("response.done", `"response":`+managedSearchResponse(managedSearchItem))
	for _, suffix := range []string{"", "\n", "\n\n"} {
		c := newOpenAIRejectedFieldTestContext(nil)
		observer := beginUpstreamResponseModelObservation(c)
		m := beginManagedSearch(c, []byte(fmt.Sprintf(managedSearchRequest, false)))
		observeBufferedResponses(ctx, nil, observer, nil, []byte(strings.TrimRight(end, "\n")+suffix))
		want := -1
		if suffix == "\n\n" {
			want = 1
		}
		checkManagedSearch(t, m.evidence(), true, want)
	}
}

func TestSourcesUsageEvidenceCombinedFailureWins(t *testing.T) {
	for _, event := range []string{"error", "response.failed", "response.incomplete", "response.canceled"} {
		t.Run(event, func(t *testing.T) {
			m := StreamUsageEvidence{Protocol: "responses"}
			m.responsesEvent(event, `{"type":"`+event+`"}`)
			before := m
			m.responsesEvent("response.completed", `{"type":"response.completed","response":{"status":"completed"}}`)
			m.responsesEvent("", "[DONE]")
			require.Equal(t, before, m)
		})
	}
}
