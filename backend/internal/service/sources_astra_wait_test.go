//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// The virtual clock exercises the actual waiting paths without a day-long
// test. The upstream stops only on the request's own cancellation signal.
type sourcesAstraWaitingUpstream struct {
	httpUpstreamRecorder
	delay    time.Duration
	attempts int
	cancel   context.CancelFunc
}

func (u *sourcesAstraWaitingUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.attempts++
	u.lastReq = req
	if u.cancel != nil {
		u.cancel()
	}
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(u.delay):
		return astraTurnResponse(astraTerminal), nil
	}
}

func TestSourcesAstraWaitHeaders(t *testing.T) {
	for _, tc := range []struct {
		name, model, initial, items, max string
		delay, wait                      time.Duration
		pass, cancel                     bool
	}{
		{"renew", "alias", `{"effort":"low"}`, astraToolPair + "," + astraRenewal, "", 2 * time.Second, 2 * time.Second, false, false},
		{"cli", astraPersistentModel, `{"effort":"max"}`, astraCLI, "", 2 * time.Second, 2 * time.Second, false, false},
		{"resume", astraPersistentModel, `{"effort":"disabled"}`, astraLow, "", 2 * time.Second, time.Second, false, false},
		{"tool-only", astraPersistentModel, `{}`, astraToolPair, "", 2 * time.Second, time.Second, false, false},
		{"other-model", "gpt-6.2-astra", `{"effort":"low"}`, astraRenewal, "", 2 * time.Second, time.Second, false, false},
		{"cap", astraPersistentModel, `{"effort":"low"}`, astraRenewal, "high", 2 * time.Second, time.Second, false, false},
		{"deadline", astraPersistentModel, `{}`, astraRenewal, "", 25 * time.Hour, 24 * time.Hour, false, false},
		{"cancel", astraPersistentModel, `{}`, astraRenewal, "", 25 * time.Hour, 0, false, true},
		{"passthrough-deadline", astraPersistentModel, `{}`, astraRenewal, "", 25 * time.Hour, 24 * time.Hour, true, false},
		{"passthrough-cancel", astraPersistentModel, `{}`, astraCLI, "", 25 * time.Hour, 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				up := &sourcesAstraWaitingUpstream{delay: tc.delay}
				if tc.cancel {
					up.cancel = cancel
				}
				svc := newOpenAIImageGenerationControlTestService(nil)
				svc.httpUpstream = up
				svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
				svc.cfg.Gateway.StreamDataIntervalTimeout = 1
				a := newOpenAIImageGenerationControlTestAccount()
				a.Extra = map[string]any{"openai_passthrough": tc.pass}
				a.Credentials["model_mapping"] = map[string]any{"alias": astraPersistentModel}
				c, _ := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
				ctx = WithOpenAIReasoningEffortPolicy(ctx, tc.max, nil, "downgrade")
				start := time.Now()
				r, err := svc.Forward(ctx, c, a, astraTurnBody(tc.model, tc.initial, tc.items))
				require.Equal(t, 1, up.attempts)
				require.Equal(t, tc.wait, time.Since(start))
				if tc.delay == tc.wait {
					require.NoError(t, err)
					require.NotNil(t, r)
					require.Equal(t, 2, r.Usage.OutputTokens)
				} else {
					require.Error(t, err)
					if tc.wait != time.Second {
						var failover *UpstreamFailoverError
						if errors.As(err, &failover) {
							require.False(t, failover.ShouldRetryNextAccount())
						}
						require.Nil(t, up.lastReq.GetBody)
						require.Error(t, up.lastReq.Context().Err())
					} else {
						var failover *UpstreamFailoverError
						require.ErrorAs(t, err, &failover)
						require.Equal(t, http.StatusGatewayTimeout, failover.StatusCode)
						// A fixed turn retains the ordinary first-output policy, even
						// after a group downgrade or a superseded persistent choice.
						require.True(t, failover.ShouldRetryNextAccount())
						require.True(t, failover.SafeToFailoverAfterWrite)
					}
				}
			})
		})
	}
}

func TestSourcesAstraWaitSSEAndTerminalUsage(t *testing.T) {
	for _, pass := range []bool{false, true} {
		for _, done := range []bool{false, true} {
			var completed *OpenAIForwardResult
			synctest.Test(t, func(t *testing.T) {
				reader, writer := io.Pipe()
				tracked := &firstOutputCloseTrackingBody{ReadCloser: reader, closed: make(chan struct{})}
				response := astraTurnResponse("")
				response.Body = tracked
				up := &httpUpstreamRecorder{resp: response}
				svc := newOpenAIImageGenerationControlTestService(up)
				svc.cfg.Gateway.StreamDataIntervalTimeout = 1
				svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
				a := newOpenAIImageGenerationControlTestAccount()
				a.Extra = map[string]any{"openai_passthrough": pass}
				c, w := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
				go func() {
					defer func() { _ = writer.Close() }()
					_, _ = io.WriteString(writer, "data: "+wsIDStart+"\n\n")
					time.Sleep(3 * time.Second)
					if done {
						_, _ = io.WriteString(writer, "data: "+`{"type":"response.incomplete","response":{"id":"resp_real","status":"incomplete","incomplete_details":{"reason":"reasoning_deadline"},"usage":{"input_tokens":11,"output_tokens":2,"total_tokens":13}}}`+"\n\n")
					} else {
						_ = writer.CloseWithError(io.ErrUnexpectedEOF)
					}
				}()
				start := time.Now()
				r, err := svc.Forward(t.Context(), c, a, astraTurnBody(astraPersistentModel, `{"effort":"low"}`, astraRenewal))
				require.Len(t, up.requests, 1)
				require.Equal(t, 3*time.Second, time.Since(start))
				if done {
					require.NoError(t, err)
					require.Contains(t, w.Body.String(), "reasoning_deadline")
					completed = r
				} else {
					require.Error(t, err)
					var failover *UpstreamFailoverError
					if errors.As(err, &failover) {
						require.False(t, failover.ShouldRetryNextAccount())
					}
				}
				select {
				case <-tracked.closed:
				default:
					t.Fatal("upstream body not closed")
				}
			})
			if done {
				// RecordUsage constructs process-wide caches with background
				// janitors, so keep it outside the isolated virtual clock.
				requireAstraTurnUsage(t, completed, "persistent", "persistent")
			}
		}
	}
}

func TestSourcesAstraWSDeadlineDoesNotSlide(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &openAIWSPassthroughFirstOutputFrameConn{
			inner:             newStagedPassthroughConn(),
			activeReadTimeout: time.Second,
			deadlineChanged:   make(chan struct{}, 1),
			resolveDeadline: func(body []byte) openAIWSPassthroughFirstOutputDeadline {
				return openAIWSPassthroughFirstOutputDeadline{timeout: sourcesAstraWaitLimit, reasoningEffort: sourcesPersistentEffort}
			},
		}
		conn.armDeadline([]byte(astraPersistentCreate))
		start := time.Now()
		time.Sleep(2 * time.Hour)
		conn.observeUpstreamActivity(coderws.MessageText, []byte(`{"type":"response.output_text.delta","delta":"test"}`))
		time.Sleep(time.Hour)
		conn.observeUpstreamActivity(coderws.MessageText, []byte(wsIDStart))
		_, _, err := conn.ReadFrame(t.Context())
		require.ErrorIs(t, err, errOpenAIWSPassthroughActiveTurnTimeout)
		require.NotErrorIs(t, err, errOpenAIWSPassthroughFirstOutputTimeout)
		require.Equal(t, 24*time.Hour, time.Since(start))
		conn.observeUpstreamActivity(coderws.MessageText, []byte(strings.Replace(astraTerminal, "response.completed", "response.incomplete", 1)))
		require.False(t, conn.deadlineState().armed)
	})
}

func TestSourcesAstraSocketDisconnectNoReplay(t *testing.T) {
	for _, mode := range []string{"pool", "ws-to-sse", "bridge", "passthrough"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			capture := &openAIWSCaptureConn{} // EOF after the upstream accepts the write
			svc, a := sourcesIDPoolService(capture)
			t.Cleanup(svc.CloseOpenAIWSPool)
			if mode == "ws-to-sse" {
				c, _ := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
				_, err := svc.Forward(ctx, c, a, astraTurnBody(astraPersistentModel, `{}`, astraRenewal))
				require.Error(t, err)
				require.Len(t, capture.writes, 1)
				require.True(t, capture.closed)
				return
			}
			up := newStagedPassthroughConn()
			recorder := &httpUpstreamRecorder{resp: astraTurnResponse(wsIDStart)}
			switch mode {
			case "bridge":
				svc.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
				a.Extra = map[string]any{"openai_apikey_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge}
				svc.httpUpstream = recorder
			case "passthrough":
				svc = newPassthroughLifecycleService(passthroughLifecycleConfig(), up)
				a = passthroughLifecycleAccount()
			}
			server, finished := startPassthroughLifecycleServer(t, ctx, svc, a)
			defer server.Close()
			conn := dialPassthroughLifecycleClientWithPayload(t, server, astraPersistentUpdate)
			defer func() { _ = conn.CloseNow() }()
			if mode == "passthrough" {
				requirePassthroughUpstreamWrite(t, up, 2*time.Second)
				up.Fail(io.ErrUnexpectedEOF)
			}
			select {
			case err := <-finished:
				require.Error(t, err)
				var failover *UpstreamFailoverError
				if errors.As(err, &failover) {
					require.False(t, failover.ShouldRetryNextAccount())
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			switch mode {
			case "pool":
				require.Len(t, capture.writes, 1)
				require.True(t, capture.closed)
			case "bridge":
				require.Len(t, recorder.requests, 1)
				require.Nil(t, recorder.lastReq.GetBody)
				require.Error(t, recorder.lastReq.Context().Err())
			case "passthrough":
				require.Empty(t, up.writes)
				select {
				case <-up.closed:
				default:
					t.Fatal("upstream still open")
				}
			}
		})
	}
}

type sourcesAstraDeliveryUpstream struct {
	httpUpstreamRecorder
	wrote    bool
	attempts int
}

func (u *sourcesAstraDeliveryUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.attempts++
	MarkHTTPUpstreamDeliveryObservable(req)
	if u.wrote {
		trace := httptrace.ContextClientTrace(req.Context())
		if trace != nil && trace.WroteHeaders != nil {
			trace.WroteHeaders()
		}
	}
	return nil, io.ErrUnexpectedEOF
}

func TestSourcesAstraDeliveryEvidence(t *testing.T) {
	for _, mode := range []string{"passthrough", "bridge"} {
		for _, wrote := range []bool{false, true} {
			up := &sourcesAstraDeliveryUpstream{wrote: wrote}
			svc := newOpenAIImageGenerationControlTestService(nil)
			svc.httpUpstream = up
			a := newOpenAIImageGenerationControlTestAccount()
			a.Extra = map[string]any{"openai_passthrough": true}
			c, _ := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
			var err error
			if mode == "bridge" {
				b := []byte(astraPersistentCreate)
				_, err = svc.proxyOpenAIWSHTTPBridgeTurn(t.Context(), c, a, "fixture", b, len(b), astraPersistentModel, "", "", "", "", 1, nil, func([]byte) error { return nil })
			} else {
				_, err = svc.Forward(t.Context(), c, a, astraTurnBody(astraPersistentModel, `{}`, astraRenewal))
			}
			var failure *UpstreamFailoverError
			require.ErrorAs(t, err, &failure, mode)
			require.Equal(t, !wrote, failure.ShouldRetryNextAccount(), mode)
			require.Equal(t, 1, up.attempts, mode)
		}
	}
}

func TestSourcesAstraTimeoutUsesOnlyOutboundTurn(t *testing.T) {
	const fixed = `{"effort":"low"}`
	const on = `{"effort":"disabled"}`
	const public = `{"experimental":{"persistent":{"deadline":"24h"}}}`
	for _, transport := range []string{"http", "passthrough", "bridge"} {
		for _, status := range []int{http.StatusRequestTimeout, http.StatusGatewayTimeout, http.StatusTooManyRequests} {
			for _, tc := range []struct {
				name, model, initial, items, ceiling string
				active                               bool
			}{
				{"fixed", astraPersistentModel, fixed, "", "", false},
				{"cli-to-low", astraPersistentModel, on, astraLow, "", false},
				{"public-to-low", astraPersistentModel, public, astraLow, "", false},
				{"historical-renewal", astraPersistentModel, fixed, astraRenewal + "," + astraCLI + "," + astraLow, "", false},
				{"cap", astraPersistentModel, fixed, astraRenewal, "high", false},
				{"other", "gpt-6.2-astra", fixed, astraCLI + "," + astraRenewal, "", false},
				{"cli", astraPersistentModel, fixed, astraCLI, "", true},
				{"renewal", astraPersistentModel, fixed, astraLow + "," + astraRenewal, "", true},
			} {
				t.Run(transport+"/"+http.StatusText(status)+"/"+tc.name, func(t *testing.T) {
					response := &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"upstream_error","message":"fixture"}}`))}
					up := &httpUpstreamRecorder{resp: response}
					svc := newOpenAIImageGenerationControlTestService(up)
					a := newOpenAIImageGenerationControlTestAccount()
					a.Extra = map[string]any{"openai_passthrough": transport == "passthrough"}
					a.Credentials["pool_mode"] = true
					a.Credentials["pool_mode_retry_status_codes"] = []any{408, 504}
					body := astraTurnBody(tc.model, tc.initial, tc.items)
					ctx := WithOpenAIReasoningEffortPolicy(t.Context(), tc.ceiling, nil, "downgrade")
					c, w := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
					var err error
					if transport == "bridge" {
						// Ingress applies policy before it gives the bridge the wire frame.
						body, _, err = ApplyReasoningEffortPolicy(body, tc.ceiling, nil, "downgrade")
						require.NoError(t, err)
						_, err = svc.proxyOpenAIWSHTTPBridgeTurn(ctx, c, a, "fixture", body, len(body), tc.model, "", "", "", "", 1, nil, func([]byte) error { return nil })
					} else {
						_, err = svc.Forward(ctx, c, a, body)
					}
					require.Len(t, up.requests, 1)
					var failure *UpstreamFailoverError
					require.ErrorAs(t, err, &failure)
					require.Equal(t, status, failure.StatusCode)
					stop := tc.active && status != http.StatusTooManyRequests
					require.Equal(t, !stop, failure.ShouldRetryNextAccount())
					require.Equal(t, stop, w.Header().Get("X-Should-Retry") == "false")
					if status != http.StatusTooManyRequests {
						require.Equal(t, !stop, failure.RetryableOnSameAccount)
					}
				})
			}
		}
	}
}

func TestSourcesAstraCancellationUsesOnlyOutboundTurn(t *testing.T) {
	for _, pass := range []bool{false, true} {
		for _, tc := range []struct {
			name, model, initial, items, ceiling string
			active                               bool
		}{
			{"ordinary", astraPersistentModel, `{"effort":"low"}`, "", "", false},
			{"cli-to-low", astraPersistentModel, `{"effort":"disabled"}`, astraLow, "", false},
			{"public-to-low", astraPersistentModel, `{}`, astraRenewal + "," + astraLow, "", false},
			{"cap", astraPersistentModel, `{}`, astraRenewal, "high", false},
			{"other", "gpt-6.2-astra", `{}`, astraRenewal, "", false},
			{"renewed", astraPersistentModel, `{"effort":"low"}`, astraRenewal, "", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					up := &sourcesAstraWaitingUpstream{delay: time.Second, cancel: cancel}
					svc := newOpenAIImageGenerationControlTestService(nil)
					svc.httpUpstream = up
					a := newOpenAIImageGenerationControlTestAccount()
					a.Extra = map[string]any{"openai_passthrough": pass}
					c, _ := newOpenAIImageGenerationControlTestContext(true, "OpenAI/Python")
					ctx = WithOpenAIReasoningEffortPolicy(ctx, tc.ceiling, nil, "downgrade")
					result, err := svc.Forward(ctx, c, a, astraTurnBody(tc.model, tc.initial, tc.items))
					require.Equal(t, 1, up.attempts)
					if tc.active {
						require.ErrorIs(t, err, context.Canceled)
						require.ErrorIs(t, up.lastReq.Context().Err(), context.Canceled)
						return
					}
					// The normal detached read can still collect confirmed usage.
					require.NoError(t, err)
					require.NotNil(t, result)
					require.Equal(t, 2, result.Usage.OutputTokens)
					_, bounded := up.lastReq.Context().Deadline()
					require.False(t, bounded)
				})
			})
		}
	}
}
