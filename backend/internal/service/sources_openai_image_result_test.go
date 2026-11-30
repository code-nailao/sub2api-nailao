//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func sourcesImageResultRequest(t *testing.T, endpoint string, n int, countBilling bool) (*gin.Context, *httptest.ResponseRecorder, []byte, *OpenAIImagesRequest) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	body := []byte(fmt.Sprintf(`{"model":"gpt-image-2","prompt":"fixture","n":%d,"images":[{"image_url":"data:image/png;base64,aW1hZ2U="}]}`, n))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key", &APIKey{Group: &Group{ImageCountBilling: countBilling}})
	parsed, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, body)
	require.NoError(t, err)
	return c, rec, body, parsed
}

func sourcesImageResultAccount() *Account {
	return &Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "fixture-only", "base_url": "https://upstream.example/v1"},
	}
}

func TestSourcesOpenAIImageResultRejectsUnconfirmedJSON(t *testing.T) {
	tests := []struct {
		name, body, code string
		status           int
	}{
		{"error", `{"error":{"code":"bad_response_status_code","message":"openai_error","type":"bad_response_status_code"}}`, "bad_response_status_code", http.StatusBadGateway},
		{"error_with_image", `{"error":{"type":"invalid_request_error","code":"invalid_image","message":"rejected"},"data":[{"url":"https://images.example/should-not-download.png"}]}`, "invalid_image", http.StatusBadRequest},
		{"accepted_task", `{"id":"task-fixture","status":"accepted"}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"empty_data", `{"data":[]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"non_image_data", `{"data":[{"status":"accepted"},{"b64_json":"","url":" "}]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"boolean_image", `{"data":[{"b64_json":false}]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"object_url", `{"data":[{"url":{}}]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"mixed_malformed_image", `{"data":[{"b64_json":"aW1hZ2U="},{"url":42}]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"boolean_output", `{"output":[{"type":"image_generation_call","result":true}]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"array_output", `{"response":{"output":[{"type":"image_edit.completed","b64_json":[]}]}}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"mixed_malformed_output", `{"output":[{"type":"image_generation_call","result":"aW1hZ2U="},{"type":"image_generation_call","url":{}}]}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"invalid_json", `{"data":`, "image_result_unconfirmed", http.StatusBadGateway},
		{"empty_body", ``, "image_result_unconfirmed", http.StatusBadGateway},
		{"usage_only", `{"usage":{"images":3,"input_tokens":10,"output_tokens":20}}`, "image_result_unconfirmed", http.StatusBadGateway},
		{"failed_response", `{"type":"response.failed","response":{"error":{"type":"server_error","code":"image_failed","message":"failed"}}}`, "image_failed", http.StatusBadGateway},
	}
	for _, endpoint := range []string{openAIImagesGenerationsEndpoint, openAIImagesEditsEndpoint} {
		for _, status := range []int{http.StatusOK, http.StatusAccepted} {
			for _, countBilling := range []bool{false, true} {
				for _, n := range []int{1, 3} {
					for _, tc := range tests {
						t.Run(fmt.Sprintf("%s/%d/count_%t/n_%d/%s", endpoint, status, countBilling, n, tc.name), func(t *testing.T) {
							c, rec, body, parsed := sourcesImageResultRequest(t, endpoint, n, countBilling)
							upstream := &httpUpstreamRecorder{resp: &http.Response{
								StatusCode: status,
								Header:     http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"fixture-request"}, "X-Should-Retry": {"true"}},
								Body:       io.NopCloser(strings.NewReader(tc.body)),
							}}
							svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
							account := sourcesImageResultAccount()
							account.Extra = map[string]any{AccountExtraImagesURLToB64JSON: true}
							result, err := svc.forwardOpenAIImagesAPIKey(c.Request.Context(), c, account, body, parsed, "")
							require.Nil(t, result, "unconfirmed output must not reach the count fallback")
							var imageErr *OpenAIImagesUpstreamError
							require.ErrorAs(t, err, &imageErr)
							var failoverErr *UpstreamFailoverError
							require.False(t, errors.As(err, &failoverErr), "do not replay a paid submission")
							require.Equal(t, tc.status, rec.Code)
							require.Equal(t, tc.code, gjson.Get(rec.Body.String(), "error.code").String())
							require.Equal(t, "fixture-request", imageErr.UpstreamRequestID)
							require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
							require.True(t, gjson.ValidBytes(rec.Body.Bytes()))
							require.Len(t, upstream.requests, 1, "no retry or error-body image download")
						})
					}
				}
			}
		}
	}
}

func TestSourcesOpenAIImageResultPreservesConfirmedImagesWithoutUsage(t *testing.T) {
	tests := []struct {
		name, body string
		count      int
	}{
		{"one", `{"data":[{"b64_json":"aW1hZ2U="}]}`, 1},
		{"multiple", `{"data":[{"b64_json":"Zmlyc3Q="},{"b64_json":"c2Vjb25k"}]}`, 2},
		{"url", `{"data":[{"url":"https://images.example/result.png"}]}`, 1},
		{"null_error", `{"error":null,"data":[{"b64_json":"aW1hZ2U="}]}`, 1},
		{"output", `{"output":[{"type":"image_generation_call","result":"aW1hZ2U="}]}`, 1},
		{"null_fields", `{"data":[{"url":null,"b64_json":"aW1hZ2U="}]}`, 1},
		{"non_image_output", `{"output":[{"type":"function_call","result":{"value":true}},{"type":"image_generation_call","result":"aW1hZ2U="}]}`, 1},
	}
	for _, countBilling := range []bool{false, true} {
		for _, n := range []int{1, 3} {
			for _, tc := range tests {
				t.Run(fmt.Sprintf("count_%t/n_%d/%s", countBilling, n, tc.name), func(t *testing.T) {
					c, rec, body, parsed := sourcesImageResultRequest(t, openAIImagesEditsEndpoint, n, countBilling)
					upstream := &httpUpstreamRecorder{resp: &http.Response{
						StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
						Body: io.NopCloser(strings.NewReader(tc.body)),
					}}
					svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
					result, err := svc.forwardOpenAIImagesAPIKey(c.Request.Context(), c, sourcesImageResultAccount(), body, parsed, "")
					require.NoError(t, err)
					require.NotNil(t, result)
					require.Equal(t, tc.count, result.ImageCount, "bill only confirmed outputs, not requested n")
					require.Equal(t, OpenAIUsage{}, result.Usage)
					require.Equal(t, http.StatusOK, rec.Code)
					require.JSONEq(t, tc.body, rec.Body.String())
					require.Len(t, upstream.requests, 1)
				})
			}
		}
	}
}

func TestSourcesOpenAIImageResultKeepsURLBackfill(t *testing.T) {
	c, rec, body, parsed := sourcesImageResultRequest(t, openAIImagesEditsEndpoint, 1, true)
	encoded := base64.StdEncoding.EncodeToString(b64BackfillPNGBytes)
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"data:image/png;base64,` + encoded + `"}]}`)),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	account := sourcesImageResultAccount()
	account.Extra = map[string]any{AccountExtraImagesURLToB64JSON: true}
	result, err := svc.forwardOpenAIImagesAPIKey(c.Request.Context(), c, account, body, parsed, "")
	require.NoError(t, err)
	require.Equal(t, 1, result.ImageCount)
	require.Equal(t, encoded, gjson.Get(rec.Body.String(), "data.0.b64_json").String())
	require.Len(t, upstream.requests, 1)
}

func TestSourcesOpenAIImageResultSanitizesDiagnosticError(t *testing.T) {
	c, rec, body, parsed := sourcesImageResultRequest(t, openAIImagesEditsEndpoint, 1, true)
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusAccepted,
		Header:     http.Header{"Content-Type": {"text/html"}, "Content-Encoding": {"gzip"}, "Set-Cookie": {"session=fixture"}, "X-Request-Id": {"fixture-request"}},
		Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"bad_response_status_code","type":"bad_response_status_code","param":"image","message":"failed at https://upstream.example/?access_token=fixture-secret"}}`)),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	result, err := svc.forwardOpenAIImagesAPIKey(c.Request.Context(), c, sourcesImageResultAccount(), body, parsed, "")
	require.Nil(t, result)
	require.Error(t, err)
	require.Equal(t, "bad_response_status_code", gjson.Get(rec.Body.String(), "error.code").String())
	require.Equal(t, "bad_response_status_code", gjson.Get(rec.Body.String(), "error.type").String())
	require.Equal(t, "image", gjson.Get(rec.Body.String(), "error.param").String())
	require.NotContains(t, rec.Body.String(), "fixture-secret")
	require.Contains(t, rec.Body.String(), "access_token=***")
	require.Equal(t, "fixture-request", rec.Result().Header.Get("X-Request-Id"))
	require.Empty(t, rec.Result().Header.Get("Set-Cookie"))
	require.Empty(t, rec.Result().Header.Get("Content-Encoding"))
	require.Equal(t, "application/json; charset=utf-8", rec.Result().Header.Get("Content-Type"))
}

func TestSourcesOpenAIImageResultSanitizesAllDiagnosticFields(t *testing.T) {
	c, rec, body, parsed := sourcesImageResultRequest(t, openAIImagesEditsEndpoint, 1, true)
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusAccepted,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"error":{
			"code":"upstream?access_token=fixture-code",
			"type":"upstream?key=fixture-type",
			"param":"image?client_secret=fixture-param",
			"message":"failed?refresh_token=fixture-message"}}`)),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	result, err := svc.forwardOpenAIImagesAPIKey(c.Request.Context(), c, sourcesImageResultAccount(), body, parsed, "")
	require.Nil(t, result)
	var imageErr *OpenAIImagesUpstreamError
	require.ErrorAs(t, err, &imageErr)
	for _, secret := range []string{"fixture-code", "fixture-type", "fixture-param", "fixture-message"} {
		require.NotContains(t, rec.Body.String(), secret)
		require.NotContains(t, err.Error(), secret)
	}
	require.Equal(t, "upstream?access_token=***", imageErr.Code)
	require.Equal(t, "upstream?key=***", imageErr.ErrorType)
	require.Equal(t, "image?client_secret=***", imageErr.Param)
	require.Equal(t, "failed?refresh_token=***", imageErr.Message)
}

func TestSourcesOpenAIImageResultAfterJSONKeepalive(t *testing.T) {
	c, rec, body, parsed := sourcesImageResultRequest(t, openAIImagesEditsEndpoint, 1, true)
	// The Images handler sets this before any heartbeat can commit the headers.
	c.Header("X-Should-Retry", "false")
	stop := StartOpenAIImagesJSONKeepalive(c, time.Hour)
	defer stop()
	require.True(t, openAIImagesJSONKeepaliveFromContext(c).beat())
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusAccepted, Header: http.Header{"Content-Type": {"application/json"}, "X-Should-Retry": {"true"}},
		Body: io.NopCloser(strings.NewReader(`{"error":{"type":"server_error","code":"image_failed","message":"failed"}}`)),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	result, err := svc.forwardOpenAIImagesAPIKey(c.Request.Context(), c, sourcesImageResultAccount(), body, parsed, "")
	require.Nil(t, result)
	var imageErr *OpenAIImagesUpstreamError
	require.ErrorAs(t, err, &imageErr)
	var failoverErr *UpstreamFailoverError
	require.False(t, errors.As(err, &failoverErr))
	require.Equal(t, http.StatusOK, rec.Code, "the heartbeat already committed the HTTP status")
	require.True(t, strings.HasPrefix(rec.Body.String(), " \n"))
	require.True(t, gjson.ValidBytes(rec.Body.Bytes()))
	require.Equal(t, "image_failed", gjson.Get(rec.Body.String(), "error.code").String())
	require.Equal(t, "false", rec.Result().Header.Get("X-Should-Retry"))
	require.Len(t, upstream.requests, 1)
}

func TestSourcesOpenAIImageResultPreservesCompletedStreamOutputOnReadError(t *testing.T) {
	c, _, body, parsed := sourcesImageResultRequest(t, openAIImagesEditsEndpoint, 3, true)
	parsed.Stream = true
	stream := "data: {\"type\":\"image_edit.completed\",\"b64_json\":\"aW1hZ2U=\",\"size\":\"1024x1024\"}\n\n"
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(io.MultiReader(strings.NewReader(stream), &openAIImagesReadErrorBody{err: io.ErrUnexpectedEOF})),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	result, err := svc.forwardOpenAIImagesAPIKey(context.Background(), c, sourcesImageResultAccount(), body, parsed, "")
	require.Error(t, err)
	require.NotNil(t, result, "the completed image must remain billable after a later read error")
	require.Equal(t, 1, result.ImageCount)
	require.Equal(t, []string{"1024x1024"}, result.ImageOutputSizes)
	require.Len(t, upstream.requests, 1)
}
