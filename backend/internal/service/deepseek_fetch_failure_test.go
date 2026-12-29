//go:build unit

package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	fetchTargetFixture  = `{"url":"https://page.example/private?token=fixture-target"}`
	fetchPrivateID      = "https://page.example/private?token=fixture-id"
	fetchFailureFixture = `{"type":"error","error":{"type":"not_found_error","message":"failed to fetch URL","param":"https://private.example/fixture-upstream?token=hidden","code":null},"request_id":"fixture-receipt"}`
	fetchPublicFailure  = `{"error":{"type":"not_found_error","message":"failed to fetch URL"}}`
)

func TestDeepSeekFetchFailureStandalone(t *testing.T) {
	for _, tc := range []struct {
		name        string
		firstDenied bool
		body        string
	}{
		{"multiple_accounts", false, fetchFailureFixture},
		{"after_auth_refusal", true, fetchPublicFailure},
		{"exact_limit", false, fetchFailureFixture + strings.Repeat(" ", deepSeekToolErrorLimit-len(fetchFailureFixture))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			accounts := []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true), deepSeekToolsTestAccount(13, true)}
			h := newDeepSeekToolsHarness(t, accounts, func(call deepSeekToolsCall) (*http.Response, error) {
				require.Equal(t, "/v1/tools/fetch", call.path)
				require.JSONEq(t, fetchTargetFixture, string(call.body))
				attempts++
				if tc.firstDenied && attempts == 1 {
					return deepSeekJSONResponse(401, `{"error":{"message":"unauthorized"}}`), nil
				}
				resp := deepSeekJSONResponse(404, tc.body)
				resp.Header.Set("X-Request-ID", "fixture-receipt")
				resp.Header.Set("X-Should-Retry", "true")
				return resp, nil
			})
			rec := httptest.NewRecorder()
			h.serve(t, t.Context(), rec, deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10), DeepSeekToolFetch, "application/json", []byte(fetchTargetFixture))
			t.Logf("downstream=1 upstream_fetch=%d journals=%d checkpoints=%d HTTP=%d", h.callCount(), len(h.journal.begins), len(h.journal.checkpoints), rec.Code)
			want := 1
			if tc.firstDenied {
				want++
			}
			require.Equal(t, want, h.callCount())
			require.Len(t, h.journal.begins, want)
			require.Empty(t, h.journal.checkpoints)
			h.requireReservationReleased(t)
			require.Equal(t, http.StatusNotFound, rec.Code)
			require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
			require.Empty(t, rec.Header().Get("X-Request-ID"))
			require.JSONEq(t, fetchPublicFailure, rec.Body.String())
		})
	}
}

func TestDeepSeekFetchFailureGroupQuote(t *testing.T) {
	key := ratedToolsKey(2)
	require.NoError(t, key.Group.FreezeSmartRouteRate(key.UserID, .5))
	accounts := []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}
	var h *deepSeekToolsHarness
	h = newDeepSeekToolsHarness(t, accounts, func(call deepSeekToolsCall) (*http.Response, error) {
		require.Equal(t, "/v1/tools/fetch", call.path)
		h.cache.mu.Lock()
		defer h.cache.mu.Unlock()
		require.Len(t, h.cache.res, 1)
		for _, amount := range h.cache.res {
			require.InDelta(t, .002, amount, 1e-12)
		}
		return deepSeekJSONResponse(http.StatusNotFound, fetchFailureFixture), nil
	})
	w := httptest.NewRecorder()
	h.serve(t, t.Context(), w, key, DeepSeekToolFetch, "application/json", []byte(fetchTargetFixture))
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, "false", w.Header().Get("X-Should-Retry"))
	require.JSONEq(t, fetchPublicFailure, w.Body.String())
	require.Equal(t, 1, h.callCount())
	require.Len(t, h.journal.begins, 1)
	require.Empty(t, h.journal.checkpoints)
	h.requireReservationReleased(t)
}

func TestDeepSeekFetchFailureOtherRejections(t *testing.T) {
	for _, tc := range []struct {
		name, op, body string
		status         int
	}{
		{"html", "fetch", "<html>route missing fixture-upstream</html>", 404},
		{"missing", "fetch", `{"error":{}}`, 404},
		{"route", "fetch", `{"error":{"type":"not_found_error","message":"route not found"}}`, 404},
		{"wrong_type", "fetch", `{"error":{"type":"route_missing","message":"failed to fetch URL"}}`, 404},
		{"message_only", "fetch", `{"error":{"message":"failed to fetch URL"}}`, 404},
		{"untrusted_suffix", "fetch", `{"error":{"type":"not_found_error","message":"failed to fetch URL: https://private.example/fixture-upstream"}}`, 404},
		{"substring", "fetch", `{"error":{"type":"not_found_error","message":"route failed to fetch URL"}}`, 404},
		{"other_message", "fetch", `{"error":{"type":"not_found_error","message":"failed to fetch URL configuration"}}`, 404},
		{"not_nested", "fetch", `{"type":"not_found_error","message":"failed to fetch URL"}`, 404},
		{"wrong_status", "fetch", fetchFailureFixture, 405},
		{"search", "search", fetchFailureFixture, 404},
		{"tts", "tts", fetchFailureFixture, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newDeepSeekToolsHarness(t, []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}, func(deepSeekToolsCall) (*http.Response, error) {
				return deepSeekJSONResponse(tc.status, tc.body), nil
			})
			input := map[string]string{"fetch": fetchTargetFixture, "search": `{"query":"test"}`, "tts": `{"text":"test"}`}[tc.op]
			rec := httptest.NewRecorder()
			h.serve(t, t.Context(), rec, deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10), tc.op, "application/json", []byte(input))
			if tc.op == "fetch" && tc.status == 404 {
				require.Equal(t, http.StatusNotFound, rec.Code)
				require.Equal(t, 1, h.callCount())
				require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
				require.JSONEq(t, `{"error":{"type":"deepseek_tool_error","message":"Fetch returned HTTP 404."}}`, rec.Body.String())
			} else {
				require.Equal(t, http.StatusBadGateway, rec.Code)
				require.Equal(t, 2, h.callCount())
				require.NotEqual(t, h.calls[0].account, h.calls[1].account)
			}
			require.Equal(t, "deepseek_tool_error", gjson.Get(rec.Body.String(), "error.type").String())
			require.NotContains(t, rec.Body.String(), "failed to fetch URL")
			require.Empty(t, h.journal.checkpoints)
			h.requireReservationReleased(t)
		})
	}
}

func TestDeepSeekFetchFailureAmbiguousBodyIsNotReplayed(t *testing.T) {
	for name, body := range map[string]io.Reader{
		"oversize":      strings.NewReader(fetchFailureFixture + strings.Repeat(" ", deepSeekToolErrorLimit-len(fetchFailureFixture)) + "!"),
		"incomplete":    io.MultiReader(strings.NewReader(fetchFailureFixture), iotestErrReader{}),
		"duplicate":     strings.NewReader(`{"error":{"type":"not_found_error","message":"failed to fetch URL","message":"route missing"}}`),
		"truncated":     strings.NewReader(strings.TrimSuffix(fetchFailureFixture, "}")),
		"contradiction": strings.NewReader(`{"error":{"type":"not_found_error","message":"failed to fetch URL","status":200}}`),
		"result":        strings.NewReader(`{"content":"fixture-upstream","error":{"type":"not_found_error","message":"failed to fetch URL"}}`),
	} {
		t.Run(name, func(t *testing.T) {
			h := newDeepSeekToolsHarness(t, []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}, func(deepSeekToolsCall) (*http.Response, error) {
				return &http.Response{StatusCode: 404, Body: io.NopCloser(body)}, nil
			})
			rec := httptest.NewRecorder()
			h.serve(t, t.Context(), rec, deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10), "fetch", "application/json", []byte(fetchTargetFixture))
			require.Equal(t, 1, h.callCount())
			require.Equal(t, http.StatusNotFound, rec.Code)
			require.Equal(t, "deepseek_tool_error", gjson.Get(rec.Body.String(), "error.type").Str)
			if name == "incomplete" || name == "oversize" {
				require.Contains(t, rec.Body.String(), "unknown")
			}
			require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
			require.NotContains(t, rec.Body.String(), "failed to fetch URL")
			require.NotContains(t, rec.Body.String(), "fixture-")
			require.Empty(t, h.journal.checkpoints)
			h.requireReservationReleased(t)
		})
	}
}

// A pre-read can consume a complete-looking JSON document and a read error
// together. Its second read then returns only EOF, hiding the original error.
type fetchInterruptedBody struct{ data string }

func (r *fetchInterruptedBody) Read(p []byte) (int, error) {
	if r.data == "" {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = ""
	return n, io.ErrUnexpectedEOF
}

func TestDeepSeekFetchFailureDispatchEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		interrupted bool
	}{
		{"success_with_usage", `{"type":"success","usage":{"count":1},"error":{"type":"not_found_error","message":"failed to fetch URL"}}`, false},
		{"usage", `{"usage":{},"error":{"type":"not_found_error","message":"failed to fetch URL"}}`, false},
		{"success_marker", `{"object":"success","error":{"type":"not_found_error","message":"failed to fetch URL"}}`, false},
		{"interrupted_complete_json", fetchFailureFixture, true},
		{"interrupted_partial_json", `{"error":`, true},
		{"partial_json", `{"error":`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, dispatch := testDispatch(t)
			h := newDeepSeekToolsHarness(t, []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}, nil)
			h.svc.httpUpstream = deepSeekHTTPFixture{fn: func(req *http.Request) (*http.Response, error) {
				require.NoError(t, BeginPersonalDispatch(req.Context()))
				_, observe := TracePersonalDispatch(req)
				resp := deepSeekJSONResponse(404, tc.body)
				if tc.interrupted {
					resp.Body = io.NopCloser(&fetchInterruptedBody{data: tc.body})
				}
				observe(resp, nil)
				return resp, nil
			}}
			w := httptest.NewRecorder()
			h.serve(t, ctx, w, deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10), DeepSeekToolFetch, "application/json", []byte(fetchTargetFixture))
			require.Equal(t, []string{"unknown"}, dispatch.outcomes)
			require.True(t, PersonalDispatchBlocked(ctx))
			require.Len(t, h.journal.begins, 1)
			require.Empty(t, h.journal.checkpoints)
			h.requireReservationReleased(t)
			require.Equal(t, 404, w.Code)
			require.Equal(t, "false", w.Header().Get("X-Should-Retry"))
			require.Equal(t, "deepseek_tool_error", gjson.Get(w.Body.String(), "error.type").Str)
			require.Contains(t, w.Body.String(), "unknown")
			require.NotContains(t, w.Body.String(), "failed to fetch URL")
			require.NotContains(t, w.Body.String(), "fixture-")
		})
	}
}

func fetchFixtureCall(id, op, args string) any {
	return map[string]any{"id": id, "type": "function", "function": map[string]any{"name": "sources_web_" + op + "_v1", "arguments": args}}
}

func fetchFixtureTurn(t *testing.T, stream bool, calls ...any) *http.Response {
	t.Helper()
	body := `{"id":"chat-fixture","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"Final answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110}}`
	if len(calls) > 0 {
		var err error
		body, err = sjson.Set(body, "choices.0.message", map[string]any{"role": "assistant", "content": nil, "tool_calls": calls})
		require.NoError(t, err)
		body, err = sjson.Set(body, "choices.0.finish_reason", "tool_calls")
		require.NoError(t, err)
	}
	return deepSeekFixtureModelResponse(t, stream, body)
}

// The supplier always speaks Chat. The gateway must preserve the caller's
// protocol through conversion, including the model's private tool results.
func TestDeepSeekFetchFailureHosted(t *testing.T) {
	for _, protocol := range []string{"chat", "responses", "messages"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", protocol, stream), func(t *testing.T) {
				models, fetches, searches := 0, 0, 0
				var continuations []string
				result, journal, wire, err := deepSeekHostedProtocolFixture(t, protocol, map[string]any{"stream": stream, "tools": deepSeekProviderTools()}, func(req *http.Request) (*http.Response, error) {
					switch req.URL.Path {
					case "/v1/tools/fetch":
						fetches++
						if req.GetBody != nil {
							t.Error("Fetch transport can replay the body")
						}
						return deepSeekJSONResponse(404, fetchFailureFixture), nil
					case "/v1/tools/search":
						searches++
						return deepSeekFixtureResponse(`{"results":[{"url":"https://success.example/page","title":"found"}]}`), nil
					}
					models++
					raw, e := io.ReadAll(req.Body)
					require.NoError(t, e)
					if models > 1 {
						continuations = append(continuations, string(raw))
					}
					switch models {
					case 1:
						return fetchFixtureTurn(t, stream, fetchFixtureCall(fetchPrivateID, "fetch", fetchTargetFixture), fetchFixtureCall("second", "fetch", " "+fetchTargetFixture+" ")), nil
					case 2:
						return fetchFixtureTurn(t, stream, fetchFixtureCall("again", "fetch", fetchTargetFixture), fetchFixtureCall("search", "search", `{"query":"test"}`)), nil
					default:
						return fetchFixtureTurn(t, stream), nil
					}
				})
				t.Logf("downstream=1 upstream_model=%d upstream_fetch=%d upstream_search=%d checkpoints=%d", models, fetches, searches, len(journal.checkpoints))
				require.NoError(t, err)
				require.Equal(t, 1, fetches)
				require.Equal(t, 3, models)
				require.Len(t, continuations, 2)
				var firstAlias string
				for _, request := range continuations {
					require.NotContains(t, request, "fixture-")
					require.NotContains(t, request, "private.example")
					require.NotContains(t, request, "page.example")
					require.Contains(t, gjson.Get(request, "tools").String(), "sources_web_search_")
					var ids, paired []string
					for _, msg := range gjson.Get(request, "messages").Array() {
						for _, call := range msg.Get("tool_calls").Array() {
							id := call.Get("id").Str
							if strings.Contains(call.Get("function.name").Str, "sources_web_fetch_") {
								require.True(t, strings.HasPrefix(id, "call_"))
							} else {
								require.Equal(t, "search", id)
							}
							ids = append(ids, id)
						}
						if msg.Get("role").Str == "tool" {
							paired = append(paired, msg.Get("tool_call_id").Str)
						}
					}
					require.NotEmpty(t, ids)
					require.Equal(t, ids, paired)
					if firstAlias == "" {
						firstAlias = ids[0]
					}
					require.Equal(t, firstAlias, ids[0])
				}
				var results []string
				for _, msg := range gjson.Get(continuations[1], "messages").Array() {
					if msg.Get("role").String() == "tool" && !strings.Contains(msg.Get("content").String(), "success.example") {
						results = append(results, msg.Get("content").String())
					}
				}
				require.Len(t, results, 3)
				for _, out := range results {
					require.JSONEq(t, `{"error":{"status":404,"type":"not_found_error","message":"failed to fetch URL"}}`, out)
				}
				require.Equal(t, 1, searches)
				require.Zero(t, result.DeepSeekTools.FetchCount)
				require.Equal(t, 1, result.DeepSeekTools.SearchCount)
				require.Equal(t, 300, result.Usage.InputTokens)
				require.Equal(t, 30, result.Usage.OutputTokens)
				require.Len(t, journal.checkpoints, 4)
				last := journal.checkpoints[3]
				usage := last.Usage.BillingSnapshot.DeepSeekTools
				require.Zero(t, usage.FetchCount)
				require.InDelta(t, usage.SearchPrice, usage.Cost(), 1e-12)
				require.InDelta(t, usage.SupplierSearchPrice, usage.SupplierCost(), 1e-12)
				require.Greater(t, last.Command.BalanceCost, usage.SearchPrice)
				require.NotContains(t, wire, "fixture-")
				require.NotContains(t, wire, "page.example")
				require.NotContains(t, wire, "private.example")
				require.NotContains(t, wire, "sources_web_")
				require.Contains(t, wire, "Final answer")
				require.Contains(t, wire, `"tool_fetch":0`)
				require.Contains(t, wire, `"tool_search":1`)
				requireFetchPublicResult(t, protocol, stream, wire, firstAlias)
			})
		}
	}
}

// A rejected target must release its own hold without changing the frozen
// quote or the dispatch order for later successful work.
func TestDeepSeekFetchFailureHostedGroupQuote(t *testing.T) {
	for _, protocol := range []string{"chat", "responses", "messages"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", protocol, stream), func(t *testing.T) {
				ctx, dispatch := testDispatch(t)
				key := ratedToolsKey(2)
				require.NoError(t, key.Group.FreezeSmartRouteRate(key.UserID, .5))
				account := deepSeekToolsTestAccount(11, true)
				account.Credentials["api_protocol"] = "chat_completions"
				account.Extra["deepseek_fetch_cost_per_call"] = .001
				models, fetches := 0, 0
				var h *deepSeekToolsHarness
				h = newDeepSeekToolsHarness(t, []Account{account}, func(call deepSeekToolsCall) (*http.Response, error) {
					require.NoError(t, BeginPersonalDispatch(call.ctx))
					var resp *http.Response
					switch call.path {
					case "/v1/tools/fetch":
						fetches++
						require.Equal(t, 1, h.cache.count())
						if fetches == 1 {
							require.JSONEq(t, fetchTargetFixture, string(call.body))
							resp = deepSeekJSONResponse(http.StatusNotFound, fetchFailureFixture)
						} else {
							require.JSONEq(t, `{"url":"https://other.example/ok"}`, string(call.body))
							resp = deepSeekFixtureResponse(`{"content":"ok"}`)
						}
					case "/v1/chat/completions":
						models++
						switch models {
						case 1:
							resp = fetchFixtureTurn(t, stream, fetchFixtureCall(fetchPrivateID, "fetch", fetchTargetFixture))
						case 2:
							require.Zero(t, h.cache.count())
							require.NotContains(t, string(call.body), "page.example")
							resp = fetchFixtureTurn(t, stream, fetchFixtureCall("again", "fetch", fetchTargetFixture),
								fetchFixtureCall("ok", "fetch", `{"url":"https://other.example/ok"}`))
						default:
							resp = fetchFixtureTurn(t, stream)
						}
					default:
						t.Fatalf("unexpected path %s", call.path)
					}
					ObservePersonalDispatch(call.ctx, VerifiedRejectionStatus(resp))
					return resp, nil
				})
				h.svc.resolver = NewModelPricingResolver(nil, h.svc.billingService)
				body := map[string]any{"model": "deepseek-flash", "stream": stream}
				if protocol == "responses" {
					body["input"] = "fixture"
				} else {
					body["messages"] = []any{map[string]any{"role": "user", "content": "fixture"}}
				}
				if protocol == "messages" {
					body["max_tokens"] = 128
				}
				wire, err := json.Marshal(body)
				require.NoError(t, err)
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(string(wire)))
				c.Set("api_key", key)
				SetDeepSeekBillingInput(c, &OpenAIRecordUsageInput{APIKey: key, User: key.User, Account: &account, PricingAt: time.Now()})
				result, _, handled, err := h.svc.forwardWithDeepSeekTools(ctx, c, &account, wire, protocol, "")
				require.NoError(t, err)
				require.True(t, handled)
				require.Equal(t, 3, models)
				require.Equal(t, 2, fetches)
				require.Equal(t, []string{"received", "next", "rejected", "received", "next", "received", "next", "received", "next"}, dispatch.outcomes)
				require.NotContains(t, w.Body.String(), "page.example")
				require.Contains(t, w.Body.String(), `"tool_fetch":1`)
				require.Len(t, h.journal.checkpoints, 4)
				for i, want := range []float64{.005, .010, .012, .017} {
					require.InDelta(t, want, h.journal.checkpoints[i].Command.BalanceCost, 1e-12)
				}
				require.Equal(t, 1, h.cache.count())
				require.NoError(t, h.svc.RecordUsage(ctx, &result.deepSeekBilling.input))
				final := h.journal.settled(t)
				require.NotNil(t, final)
				tools := final.Usage.BillingSnapshot.DeepSeekTools
				require.Equal(t, 1, tools.FetchCount)
				require.InDelta(t, .002, tools.Cost(), 1e-12)
				require.InDelta(t, .001, tools.SupplierCost(), 1e-12)
				require.InDelta(t, .017, final.Command.BalanceCost, 1e-12)
				require.Zero(t, h.cache.count())
				require.EqualValues(t, 2, h.cache.releaseCt.Load())
			})
		}
	}
}

// Exercise the personal dispatch gate and the final journal receipt, including
// a different target that the model can still fetch after a confirmed failure.
func TestDeepSeekFetchFailureSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		status      int
		wantOutcome string
	}{
		{"other_url", fetchFailureFixture, 404, "rejected"},
		{"route", `{"error":{"type":"not_found_error","message":"no such route"}}`, 404, "rejected"},
		{"unknown", "<html>fixture-upstream</html>", 404, "unknown"},
		{"contradictory", `{"type":"success","error":{"type":"not_found_error","message":"failed to fetch URL"},"usage":{}}`, 404, "unknown"},
		{"timeout", fetchFailureFixture, 408, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, dispatch := testDispatch(t)
			key := deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10)
			account := deepSeekToolsTestAccount(11, true)
			account.Credentials["api_protocol"] = "chat_completions"
			account.Extra["deepseek_fetch_cost_per_call"] = .001
			models, fetches := 0, 0
			h := newDeepSeekToolsHarness(t, []Account{account}, func(call deepSeekToolsCall) (*http.Response, error) {
				if err := BeginPersonalDispatch(call.ctx); err != nil {
					return nil, err
				}
				var resp *http.Response
				switch call.path {
				case "/v1/tools/fetch":
					fetches++
					if fetches == 1 {
						require.JSONEq(t, fetchTargetFixture, string(call.body))
						resp = deepSeekJSONResponse(tc.status, tc.body)
					} else {
						require.JSONEq(t, `{"url":"https://other.example/ok"}`, string(call.body))
						resp = deepSeekFixtureResponse(`{"content":"ok"}`)
					}
				case "/v1/chat/completions":
					models++
					require.LessOrEqual(t, models, 2)
					if models == 1 {
						resp = fetchFixtureTurn(t, false, fetchFixtureCall("a", "fetch", fetchTargetFixture), fetchFixtureCall("b", "fetch", `{"url":"https://other.example/ok"}`))
					} else {
						require.NotContains(t, string(call.body), "fixture-")
						if tc.name == "route" {
							require.Empty(t, gjson.GetBytes(call.body, "tools").Array())
							require.NotContains(t, string(call.body), "failed to fetch URL")
						}
						resp = fetchFixtureTurn(t, false)
					}
				default:
					t.Fatalf("unexpected path %s", call.path)
				}
				ObservePersonalDispatch(call.ctx, VerifiedRejectionStatus(resp))
				return resp, nil
			})
			const request = `{"model":"deepseek-flash","messages":[{"role":"user","content":"fixture"}],"tools":[{"type":"web_fetch"}]}`
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", strings.NewReader(request))
			c.Set("api_key", key)
			SetDeepSeekBillingInput(c, &OpenAIRecordUsageInput{APIKey: key, User: key.User, Account: &account, PricingAt: time.Now()})
			result, _, handled, err := h.svc.forwardWithDeepSeekTools(ctx, c, &account, []byte(request), "chat", "")
			require.True(t, handled)
			require.NotNil(t, result)
			require.GreaterOrEqual(t, len(dispatch.outcomes), 3)
			require.Equal(t, tc.wantOutcome, dispatch.outcomes[2])
			if tc.wantOutcome == "unknown" {
				require.Error(t, err)
				var failover *UpstreamFailoverError
				require.NotErrorAs(t, err, &failover)
				require.True(t, PersonalDispatchBlocked(ctx))
				require.Equal(t, 1, models)
			} else {
				require.NoError(t, err)
				require.Equal(t, 2, models)
			}
			want := 0
			if tc.name == "other_url" {
				want = 1
			}
			require.Equal(t, 1+want, fetches)
			require.Equal(t, want, h.cache.count(), "only successful work retains its hold until settlement")
			require.NoError(t, h.svc.RecordUsage(ctx, &result.deepSeekBilling.input))
			final := h.journal.settled(t)
			require.NotNil(t, final)
			tools := final.Usage.BillingSnapshot.DeepSeekTools
			require.Equal(t, want, tools.FetchCount)
			require.InDelta(t, float64(want)*tools.FetchPrice, tools.Cost(), 1e-12)
			require.InDelta(t, float64(want)*tools.SupplierFetchPrice, tools.SupplierCost(), 1e-12)
			require.Greater(t, final.Command.BalanceCost, tools.Cost())
			require.Zero(t, h.cache.count())
			require.EqualValues(t, fetches, h.cache.releaseCt.Load())
			t.Logf("downstream=1 dispatched_model=%d dispatched_fetch=%d billed_fetch=%d pending_holds=%d", models, fetches, tools.FetchCount, h.cache.count())
		})
	}
}

func requireFetchPublicResult(t *testing.T, protocol string, stream bool, wire, alias string) {
	t.Helper()
	var items []gjson.Result
	if stream {
		for _, line := range strings.Split(wire, "\n") {
			raw, ok := strings.CutPrefix(line, "data: ")
			if !ok || raw == "[DONE]" {
				continue
			}
			require.True(t, json.Valid([]byte(raw)))
			item := gjson.Parse(raw)
			switch protocol {
			case "chat":
				items = append(items, item.Get("server_tool_calls").Array()...)
			case "responses":
				if item.Get("type").Str == "response.output_item.done" || item.Get("type").Str == "response.output_item.added" {
					items = append(items, item.Get("item"))
				}
				if item.Get("type").Str == "response.completed" {
					items = append(items, item.Get("response.output").Array()...)
				}
			case "messages":
				if item.Get("type").Str == "content_block_start" {
					items = append(items, item.Get("content_block"))
				}
			}
		}
		terminal := map[string]string{"chat": "data: [DONE]", "responses": "event: response.completed", "messages": "event: message_stop"}[protocol]
		require.Equal(t, 1, strings.Count(wire, terminal))
	} else {
		path := map[string]string{"chat": "server_tool_calls", "responses": "output", "messages": "content"}[protocol]
		items = gjson.Get(wire, path).Array()
	}
	failures := 0
	var fetchID string
	successID := "ws_search"
	if protocol == "messages" {
		successID = "srvtoolu_" + successID
	}
	require.Contains(t, wire, successID)
	for _, item := range items {
		if protocol == "messages" {
			if item.Get("type").Str == "server_tool_use" && item.Get("name").Str == "web_fetch" {
				require.JSONEq(t, "{}", item.Get("input").Raw)
				fetchID = item.Get("id").Str
				require.Equal(t, "srvtoolu_ws_"+alias, fetchID)
			}
			if item.Get("type").Str != "web_fetch_tool_result" {
				continue
			}
			require.NotEmpty(t, fetchID)
			require.Equal(t, fetchID, item.Get("tool_use_id").Str)
			require.Equal(t, "web_fetch_tool_result_error", item.Get("content.type").Str)
			require.Equal(t, "url_not_accessible", item.Get("content.error_code").Str)
			item = item.Get("content")
		} else {
			if item.Get("action.type").Str != "open_page" {
				continue
			}
			require.Equal(t, "failed", item.Get("status").Str)
			require.Equal(t, "ws_"+alias, item.Get("id").Str)
			require.False(t, item.Get("action.url").Exists())
		}
		require.JSONEq(t, `{"status":404,"type":"not_found_error","message":"failed to fetch URL"}`, item.Get("error").Raw)
		failures++
	}
	want := 1
	if stream && protocol == "responses" {
		want = 3
	}
	require.Equal(t, want, failures)
}
