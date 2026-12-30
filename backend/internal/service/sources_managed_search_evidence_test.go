//go:build unit

package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	managedSearchRequest = `{"model":"gpt-5.1","stream":%t,"tools":[{"type":"web_search_preview"},{"type":"function","name":"web_search","parameters":{"type":"object"}}],"input":"private-marker-input"}`
	managedSearchItem    = `{"type":"web_search_call","id":"private-marker-first","status":"completed","action":{"type":"search","query":"private-marker-query"}}`
	managedSearchOther   = `{"type":"web_search_call","id":"private-marker-second","status":"completed"}`
	managedSearchFailed  = `{"type":"web_search_call","id":"private-marker-failed","status":"failed","error":{"message":"private-marker-error"}}`
	managedSearchMessage = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"private-marker-answer"}]}`
	managedSearchClient  = `{"type":"function_call","name":"web_search","call_id":"private-marker-local","status":"completed"}`
	managedSearchUsage   = `"usage":{"input_tokens":7,"output_tokens":1,"total_tokens":8}`
)

func FuzzStreamEvidenceLiteralHints(f *testing.F) {
	for _, n := range []int{1023, 1024, 1025, 4096} {
		for _, marker := range []string{`"response"`, `"response_id"`, `"error"`, `\u`} {
			padding := strings.Repeat("x", n-len(marker))
			f.Add(marker + padding)
			f.Add(padding + marker)
		}
	}
	for _, prefix := range []string{"", "r", "rr", strings.Repeat("r", 7), strings.Repeat("r", 8), strings.Repeat("r", 96), "中文", "\xff", `"`, `{"type":"response.output_text.delta",`} {
		for _, tail := range []string{"", `"response"`, `"response_id"`, `"response_i`, `"response.queued"`, `"error"`, `"error`, `"err"`, `"res\u0070onse"`, "\\"} {
			f.Add(prefix + tail)
		}
	}
	f.Fuzz(func(t *testing.T, data string) {
		want := strings.Contains(data, `"response_id"`) || strings.Contains(data, `"response"`) || strings.Contains(data, `\u`)
		require.Equal(t, want, managedFrameMayReference([]byte(data)))
		require.Equal(t, strings.Contains(data, `"error"`), streamMentionsError(data))
	})
}

func managedSearchResponse(items ...string) string {
	return `{"id":"private-marker-response","status":"completed","output":[` + strings.Join(items, ",") + `],` + managedSearchUsage + `}`
}

func managedSearchEvent(kind, fields string) string {
	return `data: {"type":"` + kind + `",` + fields + "}\n\n"
}

func checkManagedSearch(t *testing.T, e *ManagedSearchEvidence, declared bool, count int) {
	t.Helper()
	require.NotNil(t, e)
	require.Equal(t, declared, e.Declared)
	require.Equal(t, count >= 0, e.Complete)
	if count < 0 {
		require.Nil(t, e.CompletedCalls)
	} else {
		require.NotNil(t, e.CompletedCalls)
		require.Equal(t, count, *e.CompletedCalls)
	}
}

// Go through the actual forwarding, pricing and command builders. Every
// fixture has the same token cost, regardless of the number of searches.
func priceManagedSearch(t *testing.T, pass, stream bool, resp *http.Response, partial bool) *UsageEvidence {
	t.Helper()
	body := []byte(fmt.Sprintf(managedSearchRequest, stream))
	responses := []*http.Response{resp}
	if partial {
		body = []byte(`{"model":"gpt-5.1","stream":true,"tools":[{"type":"web_search"}],"max_tool_calls":1,"input":"private-marker-input"}`)
		responses = []*http.Response{newOpenAIRejectedFieldTestResponse(http.StatusBadRequest, toolLimitRejectedJSON), resp}
	}
	up := &httpUpstreamRecorder{responses: responses}
	account := newOpenAIRejectedFieldTestAccount()
	account.Extra["openai_passthrough"] = pass
	result, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), newOpenAIRejectedFieldTestContext(body), account, body)
	if partial {
		requireToolLimitStopped(t, err)
	} else {
		require.NoError(t, err)
	}
	require.Len(t, up.bodies, len(responses))
	return recordedManagedSearch(t, account, result, stream)
}

func recordedManagedSearch(t *testing.T, account *Account, result *OpenAIForwardResult, stream bool) *UsageEvidence {
	t.Helper()
	require.NotNil(t, result)
	require.Zero(t, result.SearchCount)
	require.Zero(t, result.WebSearchCalls)
	require.Equal(t, 7, result.Usage.InputTokens)
	require.Equal(t, 1, result.Usage.OutputTokens)

	bills := &openAIRecordUsageBillingRepoStub{}
	s := newOpenAIRecordUsageServiceWithBillingRepoForTest(&openAIRecordUsageLogRepoStub{inserted: true}, bills, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	want := expectedOpenAICost(t, s, result.Model, result.Usage, s.cfg.Default.RateMultiplier)
	require.NoError(t, s.RecordUsage(t.Context(), &OpenAIRecordUsageInput{
		Account: account, APIKey: &APIKey{ID: 1}, User: &User{ID: 1}, Result: result,
	}))
	facts := recordedStreamUsage(t, bills)
	if stream {
		require.NotNil(t, facts)
	} else {
		require.Nil(t, facts)
	}
	require.InDelta(t, want.ActualCost, bills.lastCmd.BalanceCost, 1e-9)
	raw := bills.lastCmd.Evidence.JSON()
	for _, s := range []string{"web_search_call", "private-marker", "query", "call_id", "arguments", "tool_choice"} {
		require.NotContains(t, raw, s)
	}
	var stored UsageEvidence
	require.NoError(t, json.Unmarshal([]byte(raw), &stored))
	return &stored
}

func TestSourcesUsageEvidenceManagedSearchForward(t *testing.T) {
	initial := managedSearchEvent("response.created", `"response":{"id":"private-marker-response","output":[{"type":"web_search_call","id":"old","status":"completed"}]}`)
	done := managedSearchEvent("response.output_item.done", `"item":`+managedSearchItem)
	completed := managedSearchEvent("response.web_search_call.completed", `"item_id":"private-marker-first"`)
	delta := managedSearchEvent("response.output_text.delta", `"delta":"private-marker-answer"`)
	for _, pass := range []bool{false, true} {
		for _, mode := range []string{"json", "stream", "buffered"} {
			for _, tc := range []struct {
				name, prefix, response string
				want                   int
			}{
				{"declared only", "", managedSearchResponse(managedSearchMessage), 0},
				{"client tool", "", managedSearchResponse(managedSearchClient, managedSearchMessage), 0},
				{"failed only", "", managedSearchResponse(managedSearchFailed, managedSearchMessage), 0},
				{"deduplicated", done + completed + done, managedSearchResponse(managedSearchItem, managedSearchItem, managedSearchMessage), 1},
				{"mixed", done + completed, managedSearchResponse(managedSearchItem, managedSearchFailed, managedSearchClient, managedSearchOther, managedSearchMessage), 2},
				{"missing output", "", `{"status":"completed",` + managedSearchUsage + `}`, -1},
			} {
				t.Run(fmt.Sprintf("%s/%s/pass=%t", tc.name, mode, pass), func(t *testing.T) {
					resp := newOpenAIRejectedFieldTestResponse(http.StatusOK, tc.response)
					if mode != "json" {
						resp = evidenceSSE(initial + tc.prefix + delta + managedSearchEvent("response.completed", `"response":`+tc.response))
					}
					stored := priceManagedSearch(t, pass, mode == "stream", resp, false)
					checkManagedSearch(t, stored.ManagedSearch, true, tc.want)
				})
			}
		}
	}
}

func TestSourcesUsageEvidenceManagedSearchIncompleteStream(t *testing.T) {
	prefix := managedSearchEvent("response.in_progress", `"response":{`+managedSearchUsage+`}`) +
		managedSearchEvent("response.output_item.done", `"item":`+managedSearchItem) +
		managedSearchEvent("response.output_text.delta", `"delta":"private-marker-text"`)
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct {
			name, tail string
			failure    bool
		}{
			{"missing", "", true},
			{"failed", managedSearchEvent("response.failed", `"response":{"status":"failed","error":{"message":"private-marker-error"},`+managedSearchUsage+`}`), true},
			{"incomplete", managedSearchEvent("response.incomplete", `"response":{"status":"incomplete","output":[`+managedSearchItem+`],`+managedSearchUsage+`}`), false},
			{"contradictory", managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchOther, managedSearchMessage)), false},
			{"conflicting event name", "event: response.failed\n" + managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchItem, managedSearchMessage)), false},
		} {
			t.Run(fmt.Sprintf("%s/pass=%t", tc.name, pass), func(t *testing.T) {
				e := priceManagedSearch(t, pass, true, evidenceSSE(prefix+tc.tail), tc.failure)
				checkManagedSearch(t, e.ManagedSearch, true, -1)
			})
		}
	}
}

func TestSourcesUsageEvidenceManagedSearchBoundaries(t *testing.T) {
	request := fmt.Sprintf(managedSearchRequest, true)
	one := managedSearchResponse(managedSearchItem)
	repeated := managedSearchEvent("response.completed", `"response":`+one)
	identity := `"item_id":"private-marker-first"`
	history := `{"input":[` + managedSearchItem + `]}`
	client := `{"tools":[{"type":"function","name":"web_search"},{"type":"web_search_call"},{"type":"file_search"}]}`
	declared := `{"input":[{"type":"additional_tools","tools":[{"type":"web_search"}]}],"tool_choice":"none"}`
	for _, tc := range []struct {
		name, body, wire string
		declared         bool
		want             int
	}{
		{"anonymous call", `{}`, repeated, false, 1},
		{"history alone", history, managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchMessage)), false, -2},
		{"echoed history", history, repeated, false, -1},
		{"function declaration", client, managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchClient)), false, -2},
		{"declaration only", declared, "", true, -1},
		{"initial only", request, managedSearchEvent("response.created", `"response":`+one), true, -1},
		{"added only", request, managedSearchEvent("response.output_item.added", `"item":`+managedSearchItem), true, -1},
		{"added then completed", request, managedSearchEvent("response.output_item.added", `"item":`+managedSearchItem) + repeated, true, 1},
		{"provider event only", request, managedSearchEvent("response.web_search_call.completed", identity), true, -1},
		{"contradictory tool event", request, managedSearchEvent("response.web_search_call.completed", identity+`,"status":"failed"`) + repeated, true, -1},
		{"different event item", request, managedSearchEvent("response.output_item.done", `"item_id":"other","item":`+managedSearchItem) + repeated, true, -1},
		{"failed versus completed", request, managedSearchEvent("response.web_search_call.failed", identity) + repeated, true, -1},
		{"repeated terminal", request, repeated + repeated, true, 1},
		{"different terminal", request, repeated + managedSearchEvent("response.done", `"response":`+managedSearchResponse(managedSearchOther)), true, -1},
		{"conflicting event name", request, "event: response.incomplete\n" + repeated, true, -1},
		{"untyped frame", request, "data: " + one + "\n\n", true, -1},
		{"incomplete details", request, managedSearchEvent("response.completed", `"incomplete_details":{"reason":"private-marker"},"response":`+one), true, -1},
		{"outer failure", request, managedSearchEvent("response.completed", `"status":"failed","response":`+one), true, -1},
		{"outer error", request, managedSearchEvent("response.completed", `"error":{"message":"private-marker"},"response":`+one), true, -1},
		{"other turn", request, managedSearchEvent("response.created", `"response":{"id":"different"}`) + repeated, true, -1},
		{"contradictory status", request, managedSearchEvent("response.completed", `"response":{"status":"failed","output":[`+managedSearchItem+`]}`), true, -1},
		{"unidentified", request, managedSearchEvent("response.done", `"response":`+managedSearchResponse(`{"type":"web_search_call","status":"completed"}`)), true, -1},
		{"conflicting id", request, managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchItem, strings.Replace(managedSearchItem, "completed", "failed", 1))), true, -1},
		{"conflicting copies", request, managedSearchEvent("response.completed", `"output":[],"response":`+one), true, -1},
		{"in progress", request, strings.Replace(repeated, `"status":"completed","action"`, `"status":"in_progress","action"`, 1), true, -1},
		{"missing item status", request, strings.Replace(repeated, `"status":"completed","action"`, `"action"`, 1), true, -1},
		{"duplicate field", request, strings.Replace(repeated, `"status":"completed"`, `"status":"completed","status":"failed"`, 1), true, -1},
		{"reported mismatch", request, strings.Replace(repeated, `"input_tokens":7`, `"server_side_tool_usage_details":{"web_search_calls":0},"input_tokens":7`, 1), true, -1},
		{"outer usage mismatch", request, managedSearchEvent("response.completed", `"usage":{"server_side_tool_usage_details":{"web_search_calls":0}},"response":`+one), true, -1},
		{"same web count with other tools", request, strings.Replace(repeated, `"input_tokens":7`, `"server_side_tool_usage_details":{"web_search_calls":1,"x_search_calls":2},"input_tokens":7`, 1), true, 1},
		{"oversize", request, strings.Replace(repeated, "private-marker-query", strings.Repeat("z", maxManagedSearchFrame), 1), true, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newOpenAIRejectedFieldTestContext([]byte(tc.body))
			search := beginManagedSearch(c, []byte(tc.body))
			observeOpenAISSEBody(upstreamResponseModelObserverFromContext(c), tc.wire)
			got := search.evidence()
			if tc.want == -2 {
				require.Nil(t, got)
				return
			}
			checkManagedSearch(t, got, tc.declared, tc.want)
		})
	}
}

func TestSourcesUsageEvidenceManagedSearchProgressIdentity(t *testing.T) {
	wire := managedSearchEvent("response.in_progress", `"response":{"id":"resp_A"}`) +
		managedSearchEvent("response.completed", `"response":`+strings.Replace(managedSearchResponse(managedSearchItem), "private-marker-response", "resp_B", 1))
	e := priceManagedSearch(t, false, true, evidenceSSE(wire), false)
	checkManagedSearch(t, e.ManagedSearch, true, -1)
	require.NotContains(t, e.JSON(), "resp_A")
	require.NotContains(t, e.JSON(), "resp_B")

	c := newOpenAIRejectedFieldTestContext(nil)
	search := beginManagedSearch(c, []byte(`{}`))
	observeOpenAISSEBody(upstreamResponseModelObserverFromContext(c), wire)
	checkManagedSearch(t, search.evidence(), false, -1)
	require.Empty(t, search.final)
}

func TestSourcesUsageEvidenceManagedSearchIdentityEvents(t *testing.T) {
	body := []byte(fmt.Sprintf(managedSearchRequest, true))
	response := strings.Replace(managedSearchResponse(managedSearchItem), "private-marker-response", "resp_B", 1)
	final := managedSearchEvent("response.completed", `"response":`+response)
	for _, kind := range []string{"response.created", "response.queued", "response.in_progress"} {
		for _, tc := range []struct {
			name, fields string
			want         int
		}{
			{"same", `"response_id":"resp_B","response":{"id":"resp_B"}`, 1},
			{"other snapshot", `"response":{"id":"resp_A"}`, -1},
			{"other reference", `"response_id":"resp_A"`, -1},
			{"within event", `"response_id":"resp_A","response":{"id":"resp_B"}`, -1},
			{"duplicate reference", `"response_id":"resp_B","response_id":"resp_B"`, -1},
			{"duplicate snapshot ID", `"response":{"id":"resp_B","\u0069d":"resp_A"}`, -1},
			{"duplicate response", `"response":{"id":"resp_B"},"response":{"id":"resp_A"}`, -1},
			{"null ID", `"response":{"id":null}`, -1},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				c := newOpenAIRejectedFieldTestContext(body)
				search := beginManagedSearch(c, body)
				observeOpenAISSEBody(upstreamResponseModelObserverFromContext(c), managedSearchEvent(kind, tc.fields)+final)
				checkManagedSearch(t, search.evidence(), true, tc.want)
			})
		}
	}
}

func TestSourcesUsageEvidenceManagedSearchIdentityAliases(t *testing.T) {
	body := []byte(fmt.Sprintf(managedSearchRequest, true))
	response := strings.Replace(managedSearchResponse(managedSearchItem), "private-marker-response", "resp_B", 1)
	final := managedSearchEvent("response.done", `"response":`+response)
	progress := managedSearchEvent("response.in_progress", `"response":{"id":"resp_B"}`)
	for _, tc := range []struct {
		name, wire string
		want       int
	}{
		{"unbound terminal", progress + strings.Replace(final, `"id":"resp_B",`, "", 1), -1},
		{"reference on terminal", progress + managedSearchEvent("response.done", `"response_id":"resp_B","response":`+strings.Replace(response, `"id":"resp_B",`, "", 1)), 1},
		{"across lifecycle", progress + managedSearchEvent("response.queued", `"response":{"id":"resp_A"}`) + final, -1},
		{"delta conflicting aliases", managedSearchEvent("response.output_text.delta", `"response":{"id":"resp_A"},"response_id":"resp_B","delta":"x"`) + final, -1},
		{"delta reference", managedSearchEvent("response.output_text.delta", `"response_id":"resp_A","delta":"x"`) + final, -1},
		{"duplicate delta reference", managedSearchEvent("response.output_text.delta", `"response_id":"resp_B","response_id":"resp_B"`) + final, -1},
		{"escaped reference", managedSearchEvent("response.output_text.delta", `"response\u005fid":"resp_A"`) + final, -1},
		{"untyped reference", `data: {"response_id":"resp_A"}` + "\n\n" + final, -1},
		{"item aliases", managedSearchEvent("response.output_item.done", `"response_id":"resp_B","response":{"id":"resp_A"},"item":`+managedSearchItem) + final, -1},
		{"search reference", managedSearchEvent("response.web_search_call.completed", `"response_id":"resp_A","item_id":"private-marker-first"`) + final, -1},
		{"terminal aliases", managedSearchEvent("response.done", `"response_id":"resp_A","response":`+response), -1},
		{"duplicate terminal reference", managedSearchEvent("response.completed", `"response_id":"resp_B","response_id":"resp_A","response":`+response), -1},
		{"consistent stream", progress + managedSearchEvent("response.output_text.delta", `"response_id":"resp_B","delta":"x"`) + final, 1},
		{"item and metadata IDs", managedSearchEvent("response.output_item.added", `"id":"event","item":{"type":"message","id":"item","response_id":"other"}`) + managedSearchEvent("response.output_text.delta", `"metadata":{"response_id":"other"},"delta":"response_id"`) + final, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newOpenAIRejectedFieldTestContext(body)
			search := beginManagedSearch(c, body)
			observeOpenAISSEBody(upstreamResponseModelObserverFromContext(c), tc.wire)
			checkManagedSearch(t, search.evidence(), true, tc.want)
		})
	}
}

func TestSourcesUsageEvidenceManagedSearchAttemptIsolation(t *testing.T) {
	body := []byte(fmt.Sprintf(managedSearchRequest, true))
	c := newOpenAIRejectedFieldTestContext(body)
	first := beginManagedSearch(c, body)
	observer := upstreamResponseModelObserverFromContext(c)
	observeOpenAISSEBody(observer, managedSearchEvent("response.output_item.done", `"item":`+managedSearchItem))
	checkManagedSearch(t, first.evidence(), true, -1)

	// A retry may change tools or receive an entirely different snapshot.
	next := beginManagedSearch(c, []byte(`{"input":"private-marker"}`))
	observeOpenAISSEBody(observer, managedSearchEvent("response.done", `"response":`+managedSearchResponse(managedSearchOther)))
	checkManagedSearch(t, next.evidence(), false, 1)
	checkManagedSearch(t, first.evidence(), true, -1)

	overflow := beginManagedSearch(c, body)
	for i := 0; i <= maxManagedSearchItems; i++ {
		overflow.observe([]byte(fmt.Sprintf(`{"item_id":"fixture-%d"}`, i)), "response.web_search_call.completed")
	}
	require.True(t, overflow.uncertain)
	require.Len(t, overflow.events, maxManagedSearchItems)
}

func TestSourcesUsageEvidenceManagedSearchLegacy(t *testing.T) {
	var e UsageEvidence
	require.NoError(t, json.Unmarshal([]byte(`{"version":1,"kind":"usage","input_tokens":7,"output_tokens":1}`), &e))
	require.Nil(t, e.ManagedSearch)
	require.NotContains(t, e.JSON(), "managed_search")
	cmd := &UsageBillingCommand{}
	cmd.RestoreUsageEvidence(&UsageLog{Stream: true, CreatedAt: time.Now()})
	require.Nil(t, cmd.Evidence.ManagedSearch)
	e.ManagedSearch = &ManagedSearchEvidence{Declared: true}
	require.False(t, gjson.Get(e.JSON(), "managed_search.completed_calls").Exists())
	require.True(t, gjson.Get(e.JSON(), "managed_search.declared").Bool())
	e.ManagedSearch.Complete = true
	require.NotContains(t, e.JSON(), "managed_search")
}

func TestSourcesUsageEvidenceManagedSearchSize(t *testing.T) {
	basis := UsageEvidence{Version: 1, Kind: "usage", StreamUsage: &StreamUsageEvidence{Protocol: "responses", TerminalEvent: "response.completed", EndReason: "completed"}}
	basis.SentModel = strings.Repeat("x", 4096-len(basis.JSON())-len(`,"sent_model":""`))
	before := basis.JSON()
	require.Len(t, before, 4096)
	count := 1
	basis.ManagedSearch = &ManagedSearchEvidence{Declared: true, Complete: true, CompletedCalls: &count}
	require.Equal(t, before, basis.JSON())
	require.NotNil(t, basis.ManagedSearch)
	basis.SentModel = ""
	basis.StreamUsage.EndReason = "private-marker"
	require.NotContains(t, basis.JSON(), "stream_usage")
	require.Contains(t, basis.JSON(), "managed_search")
	basis.Kind = "aggregate"
	require.NotContains(t, basis.JSON(), "managed_search")
}

func TestSourcesUsageEvidenceManagedSearchToolLimitHeaders(t *testing.T) {
	progress := managedSearchEvent("response.in_progress", `"response":{`+managedSearchUsage+`}`)
	final := "event: response.completed\n" + managedSearchEvent("response.completed", `"response":`+managedSearchResponse(managedSearchItem, managedSearchMessage))
	for _, stream := range []bool{false, true} {
		for _, pass := range []bool{false, true} {
			for _, tc := range []struct {
				name, extra string
				trusted     bool
			}{
				{"clean", "", true},
				{"ambiguous", "event: response.failed\n", false},
			} {
				t.Run(fmt.Sprintf("%s/stream=%t/pass=%t", tc.name, stream, pass), func(t *testing.T) {
					body := []byte(fmt.Sprintf(`{"model":"gpt-5.1","stream":%t,"tools":[{"type":"web_search"}],"max_tool_calls":1,"input":"private-marker-input"}`, stream))
					up := &httpUpstreamRecorder{responses: []*http.Response{
						newOpenAIRejectedFieldTestResponse(http.StatusBadRequest, toolLimitRejectedJSON),
						evidenceSSE(progress + chatText + tc.extra + final),
					}}
					account := newOpenAIRejectedFieldTestAccount()
					account.Extra["openai_passthrough"] = pass
					c, rec := chatKeepaliveContext()
					c.Request = newOpenAIRejectedFieldTestContext(body).Request
					result, err := newOpenAIRejectedFieldTestService(up).Forward(t.Context(), c, account, body)
					require.NoError(t, err)
					require.NotNil(t, result)
					require.Len(t, up.bodies, 2)
					require.True(t, gjson.GetBytes(up.bodies[0], "max_tool_calls").Exists())
					require.False(t, gjson.GetBytes(up.bodies[1], "max_tool_calls").Exists())
					require.Equal(t, http.StatusOK, rec.Code)
					require.Contains(t, rec.Body.String(), `"status":"completed"`)
					require.NotContains(t, rec.Body.String(), "event: response.failed")
					stored := recordedManagedSearch(t, account, result, stream)
					if stream {
						facts := stored.StreamUsage
						require.True(t, facts.CumulativeUsage)
						require.Equal(t, tc.trusted, facts.TerminalUsage)
						require.Equal(t, tc.trusted, facts.EndReason == "completed")
					}
					count := -1
					if tc.trusted {
						count = 1
					}
					checkManagedSearch(t, stored.ManagedSearch, true, count)
				})
			}
		}
	}
}
