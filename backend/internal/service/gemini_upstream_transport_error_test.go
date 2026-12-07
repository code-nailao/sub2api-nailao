//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// 原生与 Claude 兼容链的 Gemini 传输层失败契约：
//   - 不在同账号上重试，单次尝试后立即返回 *UpstreamFailoverError(502) 交给 handler 换号；
//   - service 不写客户端响应；
//   - 瞬时故障不摘号，持久性故障临时摘号；
//   - 客户端断开原样返回，不换号、不摘号；
//   - countTokens 以本地估算兜底。
// ---------------------------------------------------------------------------

const geminiTransportTestNativeBody = `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`

func newGeminiTransportErrorService(upstreamErr error) (*GeminiMessagesCompatService, *geminiCompatHTTPUpstreamStub, *transportTempUnschedRepoStub) {
	httpStub := &geminiCompatHTTPUpstreamStub{err: upstreamErr}
	repo := &transportTempUnschedRepoStub{}
	svc := &GeminiMessagesCompatService{
		accountRepo:  repo,
		httpUpstream: httpStub,
		cfg:          &config.Config{},
	}
	return svc, httpStub, repo
}

func requireGeminiTransportFailover(t *testing.T, err error) *UpstreamFailoverError {
	t.Helper()
	var failoverErr *UpstreamFailoverError
	require.True(t, errors.As(err, &failoverErr), "传输层错误应换号，got %T: %v", err, err)
	require.Equal(t, http.StatusBadGateway, failoverErr.StatusCode)
	require.Equal(t, string(geminiTransportFailoverBody), string(failoverErr.ResponseBody))
	require.True(t, failoverErr.ShouldRetryNextAccount())
	require.False(t, failoverErr.RetryableOnSameAccount, "传输层错误不做同账号重试")
	return failoverErr
}

func TestGeminiForwardNative_TransientTransportErrorFailsOverWithoutRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, httpStub, repo := newGeminiTransportErrorService(errors.New(`Post "https://upstream/v1beta/models/gemini-2.5-flash:generateContent": EOF`))
	c, rec := newGeminiNativeTestContext(t)

	start := time.Now()
	result, err := svc.ForwardNative(context.Background(), c, geminiPoolModeAPIKeyAccount(),
		"gemini-2.5-flash", "generateContent", false, []byte(geminiTransportTestNativeBody))

	require.Nil(t, result)
	requireGeminiTransportFailover(t, err)
	require.Equal(t, 1, httpStub.calls, "不应在同账号上重试")
	require.Less(t, time.Since(start), geminiRetryBaseDelay, "不应进入退避等待")
	require.Zero(t, repo.calls, "瞬时故障不摘号")
	require.False(t, c.Writer.Written(), "换号场景不应写客户端响应")
	require.Zero(t, rec.Body.Len())

	raw, ok := c.Get(OpsUpstreamErrorsKey)
	require.True(t, ok, "应记录 ops 上游错误事件")
	events := raw.([]*OpsUpstreamErrorEvent)
	require.Len(t, events, 1)
	require.Equal(t, "request_error", events[0].Kind)
	require.Equal(t, int64(700), events[0].AccountID)
	require.Zero(t, events[0].UpstreamStatusCode)
}

func TestGeminiForwardNative_PersistentTransportErrorEvictsAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, httpStub, repo := newGeminiTransportErrorService(errors.New(`dial tcp 1.2.3.4:443: connect: connection refused`))
	c, _ := newGeminiNativeTestContext(t)
	account := geminiPoolModeAPIKeyAccount()

	before := time.Now()
	_, err := svc.ForwardNative(context.Background(), c, account,
		"gemini-2.5-flash", "streamGenerateContent", true, []byte(geminiTransportTestNativeBody))

	requireGeminiTransportFailover(t, err)
	require.Equal(t, 1, httpStub.calls)
	require.Equal(t, 1, repo.calls, "持久性故障应临时摘号")
	require.Equal(t, account.ID, repo.lastID)
	require.WithinDuration(t, before.Add(gatewayTransportErrorTempUnschedDuration), repo.lastUntil, 5*time.Second)
	require.False(t, c.Writer.Written())
}

func TestGeminiForwardNative_ClientCanceledReturnsOriginalError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, httpStub, repo := newGeminiTransportErrorService(context.Canceled)
	c, _ := newGeminiNativeTestContext(t)

	_, err := svc.ForwardNative(context.Background(), c, geminiPoolModeAPIKeyAccount(),
		"gemini-2.5-flash", "generateContent", false, []byte(geminiTransportTestNativeBody))

	require.ErrorIs(t, err, context.Canceled)
	var failoverErr *UpstreamFailoverError
	require.False(t, errors.As(err, &failoverErr), "客户端断开不应换号")
	require.Equal(t, 1, httpStub.calls)
	require.Zero(t, repo.calls, "客户端断开不摘号")
	require.False(t, c.Writer.Written())
}

func TestGeminiForwardNative_CountTokensTransportErrorFallsBackToEstimate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, httpStub, _ := newGeminiTransportErrorService(errors.New("EOF"))
	c, rec := newGeminiNativeTestContext(t)

	result, err := svc.ForwardNative(context.Background(), c, geminiPoolModeAPIKeyAccount(),
		"gemini-2.5-flash", "countTokens", false, []byte(geminiTransportTestNativeBody))

	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, httpStub.calls)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"totalTokens"`)
}

func TestGeminiForward_TransportErrorFailsOverWithoutRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, httpStub, repo := newGeminiTransportErrorService(errors.New("read tcp 10.0.0.1:1234->1.2.3.4:443: read: connection reset by peer"))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	body := []byte(`{"model":"gemini-2.5-flash","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))

	result, err := svc.Forward(context.Background(), c, geminiPoolModeAPIKeyAccount(), body)

	require.Nil(t, result)
	requireGeminiTransportFailover(t, err)
	require.Equal(t, 1, httpStub.calls, "不应在同账号上重试")
	require.Zero(t, repo.calls)
	require.False(t, c.Writer.Written(), "换号场景不应写客户端响应")
}

type geminiOpenAITransportStub struct {
	calls int
	send  func(req *http.Request) (*http.Response, error)
}

func (s *geminiOpenAITransportStub) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	s.calls++
	defer func() { _ = req.Body.Close() }()
	return s.send(req)
}

func (s *geminiOpenAITransportStub) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return s.Do(req, proxyURL, accountID, concurrency)
}

func forwardGeminiOpenAIForReplayTest(t *testing.T, svc *GeminiMessagesCompatService, account *Account, protocol geminiOpenAIProtocol, heartbeat bool) (*ForwardResult, error, *gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	forward := svc.ForwardAsChatCompletions
	path := "/v1/chat/completions"
	body := []byte(fmt.Sprintf(`{"model":"gemini-2.5-flash","stream":%t,"messages":[{"role":"user","content":"hi"}]}`, heartbeat))
	if protocol == geminiOpenAIProtocolResponses {
		forward = svc.ForwardAsResponses
		path = "/v1/responses"
		body = []byte(fmt.Sprintf(`{"model":"gemini-2.5-flash","stream":%t,"input":"hi","store":false}`, heartbeat))
	}
	c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	if heartbeat {
		c.Header("Content-Type", "text/event-stream")
		_, err := io.WriteString(c.Writer, ": keepalive\n\n")
		require.NoError(t, err)
		c.Writer.Flush()
	}
	result, err := forward(c.Request.Context(), c, account, body)
	return result, err, c, rec
}

func TestGeminiOpenAICompatibility_TransportErrorsRespectDelivery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for protocol, protocolName := range map[geminiOpenAIProtocol]string{geminiOpenAIProtocolChatCompletions: "chat_completions", geminiOpenAIProtocolResponses: "responses"} {
		for _, tc := range []struct {
			name                                    string
			observable, wrote, dial, response, safe bool
		}{
			{name: "unobservable EOF"},
			{name: "reliable trace shows no write", observable: true, safe: true},
			{name: "typed dial error", dial: true, safe: true},
			{name: "write before reset", observable: true, wrote: true},
			{name: "write wins over dial classification", observable: true, wrote: true, dial: true},
			{name: "response proves submission despite no trace", observable: true, response: true},
		} {
			t.Run(protocolName+"/"+tc.name, func(t *testing.T) {
				repo := &transportTempUnschedRepoStub{}
				upstream := &geminiOpenAITransportStub{send: func(req *http.Request) (*http.Response, error) {
					require.Equal(t, http.MethodPost, req.Method)
					require.Nil(t, req.GetBody, "transport must not replay a paid POST")
					if tc.observable {
						MarkHTTPUpstreamDeliveryObservable(req)
					}
					if tc.wrote {
						trace := httptrace.ContextClientTrace(req.Context())
						require.NotNil(t, trace)
						require.NotNil(t, trace.WroteRequest)
						trace.WroteRequest(httptrace.WroteRequestInfo{Err: io.ErrUnexpectedEOF})
					}
					var err error = io.ErrUnexpectedEOF
					if tc.dial {
						err = &net.OpError{Op: "dial", Err: errors.New("fixture dial failure")}
					}
					if tc.response {
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, err
					}
					return nil, err
				}}
				svc := &GeminiMessagesCompatService{accountRepo: repo, httpUpstream: upstream, cfg: &config.Config{}}
				svc.cfg.Gateway.MaxSameAccountRetriesGemini = 2
				result, err, c, rec := forwardGeminiOpenAIForReplayTest(t, svc, geminiPoolModeAPIKeyAccount(), protocol, false)
				require.Nil(t, result)
				require.Equal(t, 1, upstream.calls)
				require.Zero(t, repo.calls, "a reset is not an account status failure")
				require.Len(t, c.MustGet(OpsUpstreamErrorsKey), 1)
				if tc.safe {
					requireGeminiTransportFailover(t, err)
					require.False(t, c.Writer.Written(), "known-unsent request can be sent by the next account")
					return
				}
				require.Error(t, err)
				var failover *UpstreamFailoverError
				require.False(t, errors.As(err, &failover), "unknown outcomes must not reach account failover")
				require.True(t, IsResponseCommitted(c))
				require.Equal(t, http.StatusBadGateway, rec.Code)
				require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
				require.Contains(t, rec.Body.String(), geminiOpenAIUnknownOutcomeCode)
			})
		}
	}
}

func TestGeminiOpenAICompatibility_OnlyExplicitHTTPRefusalCanRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for protocol, protocolName := range map[geminiOpenAIProtocol]string{geminiOpenAIProtocolChatCompletions: "chat_completions", geminiOpenAIProtocolResponses: "responses"} {
		for _, tc := range []struct {
			name                 string
			status, clientStatus int
			body                 string
		}{
			{"request timeout", http.StatusRequestTimeout, http.StatusRequestTimeout, `{"error":{"code":408,"message":"timed out"}}`},
			{"generic server error", http.StatusInternalServerError, http.StatusBadGateway, `{"error":{"code":500,"status":"INTERNAL"}}`},
			{"generic proxy failure", http.StatusBadGateway, http.StatusBadGateway, `<html>Bad Gateway</html>`},
			{"generic unavailable", http.StatusServiceUnavailable, http.StatusBadGateway, `{"error":{"code":503,"status":"UNAVAILABLE","message":"backend busy"}}`},
			{"gateway timeout", http.StatusGatewayTimeout, http.StatusGatewayTimeout, `{"error":{"code":504,"status":"DEADLINE_EXCEEDED"}}`},
			{"permission refused", http.StatusUnauthorized, 0, geminiSingleCheck401Body},
		} {
			t.Run(protocolName+"/"+tc.name, func(t *testing.T) {
				svc, upstream, _ := newGeminiSingleCheckService(geminiSequenceUpstreamResponse{status: tc.status, body: tc.body})
				svc.cfg.Gateway.MaxSameAccountRetriesGemini = 2
				result, err, c, rec := forwardGeminiOpenAIForReplayTest(t, svc, geminiPoolModeAPIKeyAccount(), protocol, false)
				require.Nil(t, result)
				require.Error(t, err)
				require.Equal(t, 1, upstream.calls, "must not send another generation after an uncertain outcome")
				var failover *UpstreamFailoverError
				if tc.clientStatus == 0 {
					require.ErrorAs(t, err, &failover)
					require.True(t, failover.ShouldRetryNextAccount())
					require.False(t, c.Writer.Written())
					return
				}
				require.False(t, errors.As(err, &failover))
				require.Equal(t, tc.clientStatus, rec.Code)
				require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
				require.Contains(t, rec.Body.String(), geminiOpenAIUnknownOutcomeCode)
			})
		}
		t.Run(protocolName+"/explicit capacity rejection", func(t *testing.T) {
			svc, upstream, _ := newGeminiSingleCheckService(
				geminiSequenceUpstreamResponse{status: http.StatusServiceUnavailable, body: geminiRetryTest503Body},
				geminiSequenceUpstreamResponse{status: http.StatusOK, body: geminiRetryTestOKBody},
			)
			svc.cfg.Gateway.MaxSameAccountRetriesGemini = 1
			result, err, _, rec := forwardGeminiOpenAIForReplayTest(t, svc, geminiSameAccountRetryTestAccount(), protocol, false)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, 2, upstream.calls)
			require.Equal(t, http.StatusOK, rec.Code)
		})
		t.Run(protocolName+"/gateway timeout after heartbeat", func(t *testing.T) {
			svc, upstream, _ := newGeminiSingleCheckService(geminiSequenceUpstreamResponse{status: http.StatusGatewayTimeout, body: `{"error":{"code":504}}`})
			svc.cfg.Gateway.MaxSameAccountRetriesGemini = 2
			result, err, c, rec := forwardGeminiOpenAIForReplayTest(t, svc, geminiPoolModeAPIKeyAccount(), protocol, true)
			require.Error(t, err)
			require.Nil(t, result)
			require.Equal(t, 1, upstream.calls)
			require.True(t, IsResponseCommitted(c))
			require.Equal(t, http.StatusOK, rec.Code)
			require.Contains(t, rec.Body.String(), geminiOpenAIUnknownOutcomeCode)
			if protocol == geminiOpenAIProtocolResponses {
				require.Contains(t, rec.Body.String(), "event: response.failed\n")
			} else {
				require.Contains(t, rec.Body.String(), `data: {"error":`)
			}
		})
	}
}
