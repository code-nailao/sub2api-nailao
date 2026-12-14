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

func TestSourcesAstraPersistentRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const request = `{"model":"gpt-6.3-astra","input":"test","stream":false,"reasoning":{"effort":"disabled"}}`
	const disabled = `{"error":{"type":"invalid_request_error","message":"invalid requested reasoning effort: request.reasoning.effort has invalid value \"disabled\""}}`
	const clock = `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`
	reject := func(body string) *http.Response {
		return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
	}
	for _, tc := range []struct {
		name, request, reply   string
		oauth, stop, exhausted bool
	}{
		{"oauth", request, disabled, true, false, false},
		{"api", strings.Replace(request, "gpt-6.3-astra", "public-alias", 1), clock, false, false, false},
		{"bound", strings.Replace(request, `"input"`, `"previous_response_id":"resp_parent","input"`, 1), disabled, true, true, false},
		{"bound-history", strings.Replace(request, `"input":"test"`, `"input":[{"role":"assistant","content":"prior"},{"role":"user","content":"test"}]`, 1), disabled, true, true, false},
		{"exhausted", request, disabled, true, false, true},
		{"other-error", request, strings.Replace(disabled, "invalid requested", "unrelated", 1), true, true, false},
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
				if tc.oauth {
					require.Equal(t, "disabled", gjson.GetBytes(wire, "reasoning.effort").Str)
				} else {
					require.Equal(t, "24h", gjson.GetBytes(wire, "reasoning.experimental.persistent.deadline").Str)
					require.True(t, gjson.GetBytes(wire, `tools.#(type=="clock")`).Exists())
					require.False(t, gjson.GetBytes(wire, "reasoning.effort").Exists())
				}
			}
		})
	}
}

func TestSourcesAstraPersistentIncompleteOrBound(t *testing.T) {
	const request = `{"model":"gpt-6.3-astra","input":"test","stream":true,"reasoning":{"effort":"disabled"}}`
	const refusal = `{"error":{"type":"invalid_request_error","message":"invalid requested reasoning effort: request.reasoning.effort has invalid value \"disabled\""}}`
	for _, mode := range []string{"incomplete", "project", "turn-state"} {
		t.Run(mode, func(t *testing.T) {
			response := &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(refusal))}
			up := newAstraProCapturedUpstream(response, astra200())
			h := newOpenAIResponsesFailoverTestHandler(t, up)
			c, rec := newAstraProFailoverContext(t, request)
			switch mode {
			case "incomplete":
				response.ContentLength = int64(len(refusal) + 1)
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
	const clock = `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`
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
		up := newAstraProCapturedUpstream(&http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(clock))}, astra200())
		h, _ := newSolToolsFailoverHandler(t, accounts, up)
		h.maxAccountSwitches = 3
		c, rec := newAstraProFailoverContext(t, body)
		h.Responses(c)
		_, ids, bodies := up.snapshot()
		require.Equal(t, []int64{1, 3}, ids, "passthrough=%v, status=%v", pass, rec.Code)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		for _, wire := range bodies {
			require.Equal(t, "24h", gjson.GetBytes(wire, "reasoning.experimental.persistent.deadline").Str)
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
		require.Equal(t, i < 2 || i == 5, gjson.GetBytes(wire, "reasoning.experimental.persistent").Exists())
	}
	require.Empty(t, repo.errorIDs())
	require.Empty(t, repo.rateLimitedAccountIDs())
}

func TestSourcesAstraPersistentCapacity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const persistent = `{"model":"public-alias","input":"test","reasoning":{"effort":"disabled"}}`
	const limited = `{"error":{"type":"rate_limit_error","message":"Rate limit exceeded"}}`
	const clockRejected = `{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`
	up := newAstraProCapturedUpstream(capabilityReply(429, "application/json", limited), capabilityReply(400, "application/json", clockRejected))
	h, _ := newSolToolsFailoverHandler(t, astraChatCompatibilityAccounts(true, true), up)
	c, rec := newAstraProFailoverContext(t, persistent)
	h.Responses(c)
	_, ids, _ := up.snapshot()
	require.Equal(t, []int64{1, 2}, ids)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	require.Equal(t, "rate_limit_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").Str)
}
