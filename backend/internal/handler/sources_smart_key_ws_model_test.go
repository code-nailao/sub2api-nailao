//go:build unit

package handler

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type smartWSModelCase struct {
	frames        []string
	update        string
	account       map[string]any
	channel       map[string]string
	retryMapping  map[string]any
	updateOnSlot  int32
	newRules      map[string]string
	wantWire      []string
	wantRequested []string
}

func (tc *smartWSModelCase) configure(a service.Account, group int64) (service.AccountRepository, *GatewayHandler, *service.ChannelService) {
	a.Priority = 1
	a.Credentials["model_mapping"] = tc.account
	repo := &openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{a}}
	if tc.retryMapping != nil {
		next := a
		next.ID++
		next.Priority++
		next.Credentials = map[string]any{"api_key": "fixture", "base_url": a.Credentials["base_url"], "model_mapping": tc.retryMapping}
		next.Extra = map[string]any{"openai_apikey_responses_websockets_v2_mode": service.OpenAIWSIngressModePassthrough}
		repo.accounts = append(repo.accounts, next)
	}
	platform := service.PlatformOpenAI
	// The previous turn can still be billing against its original snapshot.
	// ListAll, GetByID and Update clone the channel under the repository lock.
	channels := service.NewChannelService(&openAIWSUsageHandlerChannelRepoStub{
		groupPlatforms: map[int64]string{group: platform},
		channels: []service.Channel{{
			ID: 1, GroupIDs: []int64{group}, Status: service.StatusActive,
			ModelMapping: map[string]map[string]string{platform: maps.Clone(tc.channel)},
		}},
	}, nil, nil, nil, nil)
	generic := &GatewayHandler{gatewayService: service.NewGatewayService(
		repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, channels, nil, nil, nil, nil,
	)}
	return repo, generic, channels
}

// The HTTP bridge may retry a later turn after a definitive 429. Only
// completed requests count towards sent and the expected billing records.
type smartWSModelBridge struct {
	service.HTTPUpstream
	sent     *atomic.Int32
	wire     chan string
	failover bool
}

func (b *smartWSModelBridge) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	defer req.Body.Close()
	payload, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	model := gjson.GetBytes(payload, "model").String()
	b.wire <- model
	if b.failover && b.sent.Load() == 1 {
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":{"type":"rate_limit_error","message":"rate limit exceeded"}}`)),
		}, nil
	}
	body := fmt.Sprintf("data: "+`{"type":"response.completed","response":{"id":"resp_bridge_%d","model":%q,"status":"completed","output":[],"usage":{"input_tokens":12,"output_tokens":5}}}`+"\n\n", b.sent.Add(1), model)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestSourcesSmartKeyWSModelBinding(t *testing.T) {
	const (
		first     = "gpt-5.6-sol"
		second    = "gpt-5.6-terra"
		next      = `{"type":"response.create","model":"gpt-5.6-terra","input":[{"role":"user","content":"next"}]}`
		inherited = `{"type":"response.create","input":[]}`
		claude    = `{"type":"response.create","model":"claude-opus-4-6","input":[]}`
	)
	for _, mode := range []string{service.OpenAIWSIngressModeCtxPool, service.OpenAIWSIngressModePassthrough, service.OpenAIWSIngressModeHTTPBridge} {
		t.Run(mode, func(t *testing.T) {
			t.Run("changed while waiting on first slot", func(t *testing.T) {
				runSmartWSCase(t, mode, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
					frames: []string{wsGroupPricingFirst}, updateOnSlot: 1, newRules: map[string]string{"gpt-*": second},
				}})
			})
			t.Run("same public model retargeted while waiting", func(t *testing.T) {
				runSmartWSCase(t, mode, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
					frames: []string{wsGroupPricingFirst, wsGroupPricingSecond}, channel: map[string]string{first: first},
					updateOnSlot: 2, newRules: map[string]string{first: second},
					wantWire: []string{first}, wantRequested: []string{first},
				}})
			})
			for name, tc := range map[string]smartWSModelCase{
				"account wildcard": {
					frames: []string{wsGroupPricingFirst, claude}, account: map[string]any{first: first, "claude-*": first},
				},
				"channel wildcard to previous target": {
					frames: []string{wsGroupPricingFirst, claude}, channel: map[string]string{"claude-*": first},
				},
				"unbound switch": {frames: []string{wsGroupPricingFirst, next}},
				"ambiguous session declaration": {
					frames: []string{wsGroupPricingFirst, `{"type":"response.create","model":"gpt-5.6-sol","session":{"model":"claude-opus-4-6"}}`},
				},
			} {
				t.Run(name, func(t *testing.T) {
					tc.wantWire, tc.wantRequested = []string{first}, []string{first}
					runSmartWSCase(t, mode, smartWSCase{models: &tc, override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect"})
				})
			}
			t.Run("explicit channel alias", func(t *testing.T) {
				runSmartWSCase(t, mode, smartWSCase{override: true, models: &smartWSModelCase{
					frames: []string{wsGroupPricingFirst, next}, channel: map[string]string{second: first},
					wantWire: []string{first, first}, wantRequested: []string{first, second},
				}})
			})
		})
	}
	t.Run("passthrough inherits session update", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModePassthrough, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, inherited}, update: `{"type":"session.update","session":{"model":"claude-opus-4-6"}}`,
			channel: map[string]string{"claude-*": first}, wantWire: []string{first}, wantRequested: []string{first},
		}})
	})
	t.Run("passthrough inherits an explicitly bound model", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModePassthrough, smartWSCase{override: true, models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, inherited}, update: `{"type":"session.update","session":{"model":"gpt-5.6-terra"}}`,
			account:  map[string]any{first: first, second: second},
			wantWire: []string{first, second}, wantRequested: []string{first, second},
		}})
	})
	t.Run("exact account alias stays bound", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModeCtxPool, smartWSCase{override: true, models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, inherited}, account: map[string]any{first: second},
			wantWire: []string{second, second}, wantRequested: []string{first, first},
		}})
	})
	t.Run("bridge retry uses switched model", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModeHTTPBridge, smartWSCase{override: true, models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, next}, account: map[string]any{first: first, second: second},
			retryMapping: map[string]any{second: second}, wantWire: []string{first, second, second}, wantRequested: []string{first, second},
		}})
	})
	t.Run("retry cannot retarget an account alias", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModeHTTPBridge, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, next}, account: map[string]any{first: second, second: first},
			retryMapping: map[string]any{second: "gpt-5.4"}, wantWire: []string{second, first}, wantRequested: []string{first},
		}})
	})
	t.Run("switched model still needs a binding on retry", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModeHTTPBridge, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, next}, account: map[string]any{first: first, second: second},
			retryMapping: map[string]any{}, wantWire: []string{first, second}, wantRequested: []string{first},
		}})
	})
	t.Run("bridge alias cannot disappear on passthrough retry", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModeHTTPBridge, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
			frames: []string{wsGroupPricingFirst, next}, account: map[string]any{first: second, second: first},
			retryMapping: map[string]any{second: first}, wantWire: []string{second, first}, wantRequested: []string{first},
		}})
	})
	t.Run("update cannot stand in for first create", func(t *testing.T) {
		runSmartWSCase(t, service.OpenAIWSIngressModePassthrough, smartWSCase{override: true, wantClose: coderws.StatusPolicyViolation, wantReason: "reconnect", models: &smartWSModelCase{
			frames: []string{`{"type":"session.update","model":"gpt-5.6-sol","session":{"model":"gpt-5.6-sol"}}`},
		}})
	})
}

func TestSourcesSmartKeyWSModelPolicy(t *testing.T) {
	ctx := service.WithSmartModelSelection(t.Context(), &service.APIKey{SmartRoutePrimaryID: 1})
	gateway := newKeyBillingOpenAIGatewayService(nil)
	binding := smartWSModelBinding{client: "gpt-5.4"}
	account := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": map[string]any{"gpt-*": "gpt-5.2"}}}
	binding.resolve = gateway.SmartWSUpstreamModelResolver(account, nil)
	err := binding.check(ctx, gateway, 1, account, binding.client, binding.client, service.ChannelMappingResult{MappedModel: binding.client})
	require.ErrorIs(t, err, errOpenAIWSUnsupportedModelSwitch)
	require.False(t, shouldReportOpenAIWSProxyAccountFailure(err))
	require.Empty(t, binding.upstream)
}
