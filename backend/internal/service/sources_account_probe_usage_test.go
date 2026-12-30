//go:build unit

package service

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeReceiptDigestRequiresOneExplicitTrustedHeader(t *testing.T) {
	const name = "X-Oneapi-Request-Id"
	const marker = "fixture-reference:one_2.3"
	_, a, _ := newProbeScript("responses", "")
	h := http.Header{name: {marker}}
	require.Nil(t, probeReceiptDigest(a, h, ""))
	a.Extra[AccountExtraUpstreamRequestIDHeader] = "Authorization"
	require.Nil(t, probeReceiptDigest(a, http.Header{"Authorization": {marker}}, ""))
	a.Extra[AccountExtraUpstreamRequestIDHeader] = strings.ToLower(name)
	want := sha256.Sum256([]byte(marker))
	require.Equal(t, want[:], probeReceiptDigest(a, h, ""))
	require.Len(t, probeReceiptDigest(a, http.Header{name: {strings.Repeat("z", 64)}}, ""), sha256.Size)
	for _, bad := range []http.Header{
		nil, {name: nil}, {name: {""}}, {name: {marker, marker}},
		{name: {marker}, strings.ToLower(name): {marker}}, {"X-Request-ID": {marker}},
		{name: {" " + marker}}, {name: {"a,b"}}, {name: {"literal/value"}},
		{name: {"中文"}}, {name: {strings.Repeat("z", 65)}},
		{name: {"Sk-example"}}, {name: {"BEARER"}}, {name: {"EyJdata"}},
	} {
		require.Nil(t, probeReceiptDigest(a, bad, ""))
	}
	require.Nil(t, probeReceiptDigest(a, h, marker))
	require.Nil(t, probeReceiptDigest(nil, h, ""))
	_, oauth, _ := newProbeScript("codex", "")
	oauth.Extra[AccountExtraUpstreamRequestIDHeader] = name
	require.Nil(t, probeReceiptDigest(oauth, h, ""))
}

func TestObserveOpenAIAccountReceiptIsPrivateAndTerminalOnly(t *testing.T) {
	const marker = "fixture-reference:one_2.3"
	end := probeSSE(`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":6,"output_tokens":1,"total_tokens":7}}}`)
	for _, tc := range []struct {
		wire  string
		valid bool
	}{
		{probeTextDelta + end, true},
		{probeTextDelta + probeResponseEnd, false},
		{probeTextDelta, false},
		{end, false},
	} {
		s, a, up := newProbeScript("responses", tc.wire)
		a.Extra[AccountExtraUpstreamRequestIDHeader] = "X-Oneapi-Request-Id"
		up.handle = func(*http.Request, string, int64, int) (*http.Response, error) {
			response := newJSONResponse(http.StatusOK, tc.wire)
			response.Header = http.Header{"X-Oneapi-Request-Id": {marker}}
			return response, nil
		}
		got := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
		require.Equal(t, 1, up.count)
		if tc.valid {
			want := sha256.Sum256([]byte(marker))
			require.Equal(t, want[:], got.receiptDigest)
			encoded, err := json.Marshal(got)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), marker)
			require.NotContains(t, string(encoded), base64.StdEncoding.EncodeToString(want[:]))
		} else {
			require.Nil(t, got.receiptDigest)
		}
	}
}

func TestAccountProbeOnlyFinalUsage(t *testing.T) {
	const usage = `"usage":{"input_tokens":7,"output_tokens":5,"total_tokens":12,"input_tokens_details":{"cached_tokens":0}}`
	const chat = `"usage":{"prompt_tokens":7,"completion_tokens":5,"total_tokens":12,"prompt_tokens_details":{"cached_tokens":0}}`
	finish := probeSSE(`{"type":"response.completed","response":{"status":"completed",` + usage + `}}`)
	trailer := probeSSE(`{"choices":[],` + chat + `}`)
	prelude := probeSSE(`{"type":"gateway.status.delta","delta":"waiting","metadata":{"gateway_status":"waiting"}}`)
	heartbeat := probeSSE(`{"type":"codex.client.keepalive"}`)
	polluted := probeSSE(`{"type":"gateway.status.delta","delta":"wait","metadata":{"gateway_status":"wait"},` + usage + `}`)
	for _, c := range []struct {
		name, format, wire string
		meter, success     bool
	}{
		{"responses", "responses", probeTextDelta + finish, true, true},
		{"status then terminal usage", "responses", prelude + probeTextDelta + finish, true, true},
		{"status and heartbeat", "codex", prelude + heartbeat + probeTextDelta + finish, true, true},
		{"status without usage", "responses", prelude + probeTextDelta + probeResponseEnd, false, true},
		{"usage on status is invalid", "responses", polluted + probeTextDelta + finish, false, false},
		{"status after output", "codex", probeTextDelta + prelude + finish, false, false},
		{"codex done", "codex", probeTextDelta + probeSSE(`{"type":"response.done","response":{`+usage+`}}`), true, true},
		{"chat after stop", "chat", probeChatDelta + probeChatStop + trailer + probeChatEnd, true, true},
		{"chat stop", "chat", probeChatDelta + probeSSE(`{"choices":[{"delta":{},"finish_reason":"stop"}],`+chat+`}`) + probeChatEnd, true, true},
		{"no completion", "chat", probeChatDelta + probeChatStop + trailer, false, false},
		{"before stop", "chat", probeChatDelta + trailer + probeChatStop + probeChatEnd, false, true},
		{"multiple trailers", "chat", probeChatDelta + probeChatStop + trailer + trailer + probeChatEnd, false, true},
		{"missing", "responses", probeTextDelta + probeResponseEnd, false, true},
		{"conflicting totals", "responses", probeTextDelta + probeSSE(`{"type":"response.completed","response":{"usage":{"input_tokens":7,"output_tokens":5,"total_tokens":7}}}`), false, true},
		{"nonfinal", "responses", probeSSE(`{"type":"response.created","response":{"id":"fixture","status":"in_progress",`+usage+`}}`) + probeTextDelta + probeResponseEnd, false, true},
		{"failed terminal", "responses", probeTextDelta + probeSSE(`{"type":"response.failed","response":{`+usage+`}}`), false, false},
		{"ambiguous answer", "responses", probeTextDelta + probeSSE(`{"type":"response.completed","response":{"output_text":"other",`+usage+`}}`), false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a, up := newProbeScript(c.format, c.wire)
			got := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
			require.Equal(t, 1, up.count)
			require.Equal(t, c.success, got.ErrorCode == "", got.ErrorCode)
			if c.success {
				require.Equal(t, "OK", got.Output)
			}
			if !c.meter {
				require.Nil(t, got.Usage)
				return
			}
			require.NotNil(t, got.Usage)
			require.Equal(t, int64(12), got.Usage.TotalTokens)
			require.NotNil(t, got.Usage.CacheReadTokens)
			require.Zero(t, *got.Usage.CacheReadTokens)
			require.Nil(t, got.Usage.CacheWriteTokens)
		})
	}
}
