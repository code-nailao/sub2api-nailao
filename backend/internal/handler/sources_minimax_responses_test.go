//go:build unit

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func miniMaxResponsesFixture() (service.Account, *service.APIKey) {
	group := &service.Group{ID: 31, Platform: service.PlatformMiniMax, Status: service.StatusActive}
	account := service.Account{
		ID: 1, Platform: group.Platform, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{group.ID},
		Credentials: map[string]any{"api_protocol": service.APIProtocolAdaptive, "api_key": "fixture"},
		Extra:       map[string]any{service.MiniMaxBodyPassthroughExtraKey: true},
	}
	return account, &service.APIKey{ID: 32, Group: group, GroupID: &group.ID, User: &service.User{ID: 33, Status: service.StatusActive}}
}

func TestMiniMaxResponsesStatelessPassthrough(t *testing.T) {
	const reply = `{"id":"resp_done","created_at":1700000000,"object":"response","model":"MiniMax-M4","status":"completed","output":[],"usage":{"input_tokens":17,"output_tokens":6},"previous_response_id":null,"conversation":null,"store":false}`
	const history = `"input":[{"role":"user","content":"fixture"},{"type":"function_call","call_id":"call_a","name":"lookup","arguments":"{}"},{"type":"function_call_output","call_id":"call_a","output":"fixture"}]`
	const extra = `"truncation":"auto","parallel_tool_calls":false,"safety_identifier":"fixture","vendor":{"store":true,"conversation":"nested","n":9007199254740993}`
	for _, stream := range []bool{false, true} {
		for _, tc := range []struct{ name, fields, want string }{
			{"unknown", `"previous_response_id":"resp_unknown"`, `"previous_response_id":null`},
			{"escaped", `"previous_\u0072esponse_id" : "resp_unknown", "store": false`, `"previous_\u0072esponse_id" : null, "store": false`},
			{"owned", `"previous_response_id":"resp_owned"`, `"previous_response_id":null`},
			{"store", `"store":true`, `"store":false`},
			{"conversation", `"conversation":"conv_test"`, `"conversation":null`},
			{"object", `"conversation":{"id":"conv_test"}`, `"conversation":null`},
			{"combined", `"store":true,"previous_response_id":"resp_unknown","conversation":"conv_test"`, `"store":false,"previous_response_id":null,"conversation":null`},
			{"explicit false", `"store":false`, `"store":false`},
			{"nulls", `"store":null,"previous_response_id":null,"conversation":null`, `"store":null,"previous_response_id":null,"conversation":null`},
		} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				account, key := miniMaxResponsesFixture()
				response, contentType := reply, "application/json"
				if stream {
					account.Credentials["api_protocol"] = service.APIProtocolResponses
					response = "event: response.completed\ndata: " + `{"type":"response.completed","response":` + reply + "}\n\n"
					contentType = "text/event-stream"
				}
				up := newAstraProCapturedUpstream(&http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(response))})
				h, _ := newSolToolsFailoverHandler(t, []service.Account{account}, up)
				if tc.name == "owned" {
					require.NoError(t, h.gatewayService.BindOpenAIHTTPResponseOwner(context.Background(), *key.GroupID, "resp_owned", key.User.ID, key.ID))
				}
				prefix := fmt.Sprintf(`{ "model":"MiniMax-M4","stream":%t,%s,%s,`, stream, history, extra)
				rec := serveNonStreamingTestResponses(h, key, prefix+tc.fields+"}")
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				if stream {
					require.Contains(t, rec.Body.String(), "response.completed")
				} else {
					require.JSONEq(t, reply, rec.Body.String())
				}
				require.NotContains(t, rec.Body.String(), "response.failed")
				_, ids, bodies := up.snapshot()
				require.Equal(t, []int64{account.ID}, ids)
				require.Equal(t, prefix+tc.want+"}", string(bodies[0]))
			})
		}
	}
}

func TestMiniMaxResponsesStateGuards(t *testing.T) {
	for _, guard := range []string{"off", "mixed", "bridge", "smart", "other platform", "orphan output", "invalid store", "invalid conversation", "invalid id", "duplicate"} {
		t.Run(guard, func(t *testing.T) {
			account, key := miniMaxResponsesFixture()
			var others []service.Account
			body := `{"model":"MiniMax-M4","input":"fixture","previous_response_id":"resp_unknown"}`
			want := "previous_response_id is not available"
			switch guard {
			case "off":
				account.Extra = nil
			case "mixed":
				other := account
				other.ID, other.Extra = 2, nil
				others = append(others, other)
			case "bridge":
				account.Credentials["api_protocol"] = service.APIProtocolChatCompletions
			case "smart":
				key.SmartRoutePrimaryID = key.Group.ID
			case "other platform":
				key.Group.Platform, account.Platform = service.PlatformOpenAI, service.PlatformOpenAI
			case "orphan output":
				body = `{"model":"MiniMax-M4","input":[{"type":"function_call_output","call_id":"call_a","output":"fixture"}],"previous_response_id":"resp_unknown"}`
				want = "function_call_output requires"
			case "invalid store":
				body = `{"model":"MiniMax-M4","input":"fixture","store":"true"}`
				want = "store"
			case "invalid conversation":
				body = `{"model":"MiniMax-M4","input":"fixture","conversation":[]}`
				want = "conversation"
			case "invalid id":
				body = `{"model":"MiniMax-M4","input":"fixture","previous_response_id":123}`
				want = "previous_response_id"
			case "duplicate":
				body = `{"model":"MiniMax-M4","input":"fixture","store":false,"st\u006fre":true}`
				want = "store"
			}
			up := newAstraProCapturedUpstream()
			h, _ := newSolToolsFailoverHandler(t, append(others, account), up)
			rec := serveNonStreamingTestResponses(h, key, body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), want)
			_, ids, _ := up.snapshot()
			require.Empty(t, ids)
		})
	}
}

func TestMiniMaxResponsesKeepsOtherRoutes(t *testing.T) {
	for _, tc := range []struct{ name, path, input string }{
		{"compact", "/v1/responses/compact", `"input":"fixture"`},
		{"compact v2", "/v1/responses", `"input":[{"type":"compaction_trigger"}],"stream":true`},
		{"composite", "/v1/responses", `"input":"fixture"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acc, key := miniMaxResponsesFixture()
			up := newAstraProCapturedUpstream()
			h, _ := newSolToolsFailoverHandler(t, []service.Account{acc}, up)
			c, rec := newGenericNonStreamingContext(key.Group, tc.path, `{"model":"MiniMax-M4","previous_response_id":"resp_unknown",`+tc.input+`}`)
			if tc.name == "composite" {
				key.Group.Platform = service.PlatformComposite
				c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), service.PlatformMiniMax))
			}
			h.Responses(c)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "previous_response_id is not available")
			_, ids, _ := up.snapshot()
			require.Empty(t, ids)
		})
	}
}

type miniMaxChangedAccountCache struct{ fakeSchedulerCache }

func (cache *miniMaxChangedAccountCache) GetAccount(ctx context.Context, id int64) (*service.Account, error) {
	acc, err := cache.fakeSchedulerCache.GetAccount(ctx, id)
	if err != nil || acc == nil {
		return acc, err
	}
	fresh := *acc
	fresh.Extra = nil
	return &fresh, nil
}

func TestMiniMaxResponsesRechecksSelectedAccount(t *testing.T) {
	account, key := miniMaxResponsesFixture()
	up := newAstraProCapturedUpstream()
	h, repo := newSolToolsFailoverHandler(t, []service.Account{account}, up)
	cache := &miniMaxChangedAccountCache{fakeSchedulerCache{accounts: []*service.Account{&account}}}
	snapshot := service.NewSchedulerSnapshotService(cache, nil, repo, nil, h.cfg)
	h.gatewayService = service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, h.cfg,
		snapshot, nil, nil, nil, nil, up, nil, nil, nil, nil, nil, nil, nil, nil)
	rec := serveNonStreamingTestResponses(h, key, `{"model":"MiniMax-M4","input":"fixture","stream":true,"previous_response_id":"resp_unknown"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "full input")
	_, ids, _ := up.snapshot()
	require.Empty(t, ids)
}
