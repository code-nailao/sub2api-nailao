//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const astraDisabledRejection = `{"error":{"type":"invalid_request_error","message":"invalid requested reasoning effort: request.reasoning.effort has invalid value \"disabled\""}}`

func TestSourcesAstraPersistentRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const request = `{"model":"gpt-6.3-astra","input":"test","stream":false,"reasoning":{"effort":"disabled"}}`
	alias := strings.Replace(request, "gpt-6.3-astra", "public-alias", 1)
	reject := func(body string) *http.Response {
		return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
	}
	for _, tc := range []struct {
		name, request, reply   string
		oauth, stop, exhausted bool
	}{
		{"oauth", request, astraDisabledRejection, true, false, false},
		{"api", alias, astraDisabledRejection, false, false, false},
		{"bound", strings.Replace(request, `"input"`, `"previous_response_id":"resp_parent","input"`, 1), astraDisabledRejection, true, true, false},
		{"bound-history", strings.Replace(request, `"input":"test"`, `"input":[{"role":"assistant","content":"prior"},{"role":"user","content":"test"}]`, 1), astraDisabledRejection, true, true, false},
		{"exhausted", request, astraDisabledRejection, true, false, true},
		{"wrapped", alias, strings.Replace(astraDisabledRejection, `"message"`, `"code":"upstream_error","message"`, 1), false, true, false},
		{"already-used", alias, strings.Replace(astraDisabledRejection, `{"error"`, `{"usage":{"output_tokens":1},"error"`, 1), false, true, false},
		{"other-error", request, strings.Replace(astraDisabledRejection, "invalid requested", "unrelated", 1), true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := astra200()
			if tc.exhausted {
				next = reject(tc.reply)
			}
			up := newAstraProCapturedUpstream(reject(tc.reply), next)
			var h *OpenAIGatewayHandler
			if tc.oauth {
				h = newOpenAIResponsesFailoverTestHandler(t, up)
			} else {
				h, _ = newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
			}
			c, rec := newAstraProFailoverContext(t, tc.request)
			h.Responses(c)
			_, ids, bodies := up.snapshot()
			if tc.name == "bound" {
				// An unbound parent is rejected at ingress before any account can execute.
				require.Empty(t, ids)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Contains(t, rec.Body.String(), "previous_response_id")
				return
			}
			if tc.stop {
				require.Len(t, ids, 1)
				require.NotEqual(t, http.StatusOK, rec.Code)
			} else {
				require.Len(t, ids, 2)
				require.NotEqual(t, ids[0], ids[1])
			}
			if tc.exhausted || tc.name == "bound-history" {
				require.Equal(t, 400, rec.Code)
				require.Contains(t, rec.Body.String(), "persistent mode")
			} else if !tc.stop {
				require.Equal(t, 200, rec.Code)
			}
			for _, wire := range bodies {
				require.Equal(t, "disabled", gjson.GetBytes(wire, "reasoning.effort").Str)
				require.False(t, gjson.GetBytes(wire, "reasoning.experimental.persistent").Exists())
				require.False(t, gjson.GetBytes(wire, `tools.#(type=="clock")`).Exists())
			}
		})
	}
}

func TestSourcesAstraPersistentIncompleteOrBound(t *testing.T) {
	const request = `{"model":"gpt-6.3-astra","input":"test","stream":true,"reasoning":{"effort":"disabled"}}`
	for _, mode := range []string{"incomplete", "project", "turn-state"} {
		t.Run(mode, func(t *testing.T) {
			response := &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(astraDisabledRejection))}
			up := newAstraProCapturedUpstream(response, astra200())
			h := newOpenAIResponsesFailoverTestHandler(t, up)
			c, rec := newAstraProFailoverContext(t, request)
			switch mode {
			case "incomplete":
				response.ContentLength = int64(len(astraDisabledRejection) + 1)
			case "project":
				c.Request.Header.Set("OpenAI-Project", "fixture")
			case "turn-state":
				c.Request.Header.Set("x-codex-turn-state", "state")
			}
			h.Responses(c)
			_, ids, _ := up.snapshot()
			require.Len(t, ids, 1)
			require.NotEqual(t, 200, rec.Code)
		})
	}
}

func TestSourcesAstraPersistentRetryRequiresCompatibleModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	template := `{"model":"public-alias","input":"test","reasoning":{"effort":"disabled"}}`
	for _, pass := range []bool{false, true} {
		accounts := astraChatCompatibilityAccounts(true, true, true)
		model := "public-alias"
		if pass {
			model = "gpt-6.3-astra"
		}
		body := strings.Replace(template, "public-alias", model, 1)
		for i := range accounts {
			accounts[i].Credentials["model_mapping"] = map[string]any{model: "gpt-6.3-astra"}
			accounts[i].Extra["openai_passthrough"] = pass && i != 1
		}
		accounts[1].Credentials["model_mapping"] = map[string]any{model: "gpt-6.2-astra"}
		up := newAstraProCapturedUpstream(&http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(astraDisabledRejection))}, astra200())
		h, _ := newSolToolsFailoverHandler(t, accounts, up)
		h.maxAccountSwitches = 3
		c, rec := newAstraProFailoverContext(t, body)
		h.Responses(c)
		_, ids, bodies := up.snapshot()
		require.Equal(t, []int64{1, 3}, ids, "passthrough=%v, status=%v", pass, rec.Code)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		for _, wire := range bodies {
			require.Equal(t, "disabled", gjson.GetBytes(wire, "reasoning.effort").Str)
			require.False(t, gjson.GetBytes(wire, `tools.#(type=="clock")`).Exists())
			require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(wire, "model").Str)
		}
	}
}

func TestSourcesAstraPersistentClockIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const persistent = `{"model":"public-alias","input":"test","reasoning":{"effort":"disabled"},"tools":[{"type":"clock"}]}`
	const ordinary = `{"model":"public-alias","input":"test","tools":[{"type":"clock"}]}`
	const clockRejected = `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`
	reject := func() *http.Response {
		return capabilityReply(http.StatusBadRequest, "application/json", clockRejected)
	}
	// Both requests declare the same clock. Only an ordinary tool
	// rejection should affect subsequent ordinary invocations.
	up := newAstraProCapturedUpstream(reject(), astra200(), reject(), astra200(), astra200(), astra200())
	h, repo := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
	requireCapabilitySuccess(t, h, persistent, ordinary, ordinary, persistent)
	_, ids, bodies := up.snapshot()
	require.Equal(t, []int64{1, 2, 1, 2, 2, 1}, ids)
	for i, wire := range bodies {
		require.Len(t, gjson.GetBytes(wire, `tools.#(type=="clock")#`).Array(), 1)
		require.Equal(t, i < 2 || i == 5, gjson.GetBytes(wire, "reasoning.effort").Str == "disabled")
		require.False(t, gjson.GetBytes(wire, "reasoning.experimental.persistent").Exists())
	}
	require.Empty(t, repo.errorIDs())
	require.Empty(t, repo.rateLimitedAccountIDs())
}

func TestSourcesAstraPersistentCapacity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const persistent = `{"model":"public-alias","input":"test","reasoning":{"effort":"disabled"}}`
	const limited = `{"error":{"type":"rate_limit_error","message":"Rate limit exceeded"}}`
	up := newAstraProCapturedUpstream(capabilityReply(429, "application/json", limited), capabilityReply(400, "application/json", astraDisabledRejection))
	h, _ := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
	c, rec := newAstraProFailoverContext(t, persistent)
	h.Responses(c)
	_, ids, _ := up.snapshot()
	require.Equal(t, []int64{1, 2}, ids)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	require.Equal(t, "rate_limit_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").Str)
}

// The client chooses its persistent protocol. API key authentication alone
// does not advertise support for hosted tools or public reasoning options.
func TestSourcesAstraPersistentPreservesClientProtocol(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ name, fields string }{
		{"codex", `"reasoning":{"effort":"disabled","summary":"auto","context":"all_turns"},"input":"test"`},
		{"update", `"reasoning":{"effort":"low"},"input":[{"role":"user","content":"test"},{"type":"configuration_update","reasoning":{"effort":"disabled"}}]`},
		{"superseded", `"reasoning":{"effort":"low"},"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"high"}},{"role":"user","content":"test"}]`},
		{"escaped", `"reasoning":{"effort":"dis\u0061bled"},"input":"test"`},
		{"public", `"reasoning":{"experimental":{"persistent":{"deadline":"3h"}}},"input":"test","tools":[{"type":"clock"}]`},
		{"client-tools", `"reasoning":{"effort":"disabled"},"input":"test","tools":[{"type":"function","name":"lookup"},{"type":"clock"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"model":"gpt-6.3-astra",` + tc.fields + `}`
			for _, pass := range []bool{false, true} {
				accounts := astraChatCompatibilityAccounts(true)
				accounts[0].Credentials["model_mapping"] = map[string]any{"gpt-6.3-astra": "gpt-6.3-astra"}
				accounts[0].Extra["openai_passthrough"] = pass
				up := newAstraProCapturedUpstream(astra200())
				h, _ := newSolToolsFailoverHandler(t, accounts, up)
				c, rec := newAstraProFailoverContext(t, body)
				c.Request.Header.Set("User-Agent", "codex_cli_rs/0.166.0")
				h.Responses(c)
				_, _, sent := up.snapshot()
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.Len(t, sent, 1)
				for _, key := range []string{"reasoning", "input", "tools"} {
					want, got := gjson.Get(body, key), gjson.GetBytes(sent[0], key)
					if !want.Exists() {
						require.False(t, got.Exists(), "passthrough=%v key=%s", pass, key)
						continue
					}
					require.JSONEq(t, want.Raw, got.Raw, "passthrough=%v key=%s", pass, key)
				}
			}
		})
	}
}
