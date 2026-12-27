package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newDeepSeekIngressRouter(t *testing.T, runMode string, cache service.BillingCache) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{RunMode: runMode, Gateway: config.GatewayConfig{MaxBodySize: 128 << 20, TextMaxBodySize: 1 << 20}}
	billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	gateway := handler.NewOpenAIGatewayHandler(nil, nil, billing, nil, nil, nil, nil, nil, cfg)
	group := allowlistGroup(service.PlatformDeepseek, false)
	price := float64(1)
	group.SearchPricePer1k = &price
	group.DeepSeekTools = service.DeepSeekToolsConfig{
		Enabled: true, FetchPricePer1K: &price, OCRPricePer1KPages: &price,
		ASRPricePerHour: &price, TTSPricePer10KChars: &price,
	}
	router := gin.New()
	RegisterGatewayRoutes(router, &handler.Handlers{
		Gateway: &handler.GatewayHandler{}, OpenAIGateway: gateway,
		AsyncImage: handler.NewAsyncImageHandler(nil, nil),
	}, middleware.APIKeyAuthMiddleware(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
			GroupID: &group.ID, Group: group, User: &service.User{ID: 1},
		})
		// No authenticated subject or supplier is needed to test the ingress and
		// local upload parsing before moderation, scheduling or settlement.
		c.Next()
	}), nil, nil, nil, nil, nil, cfg)
	return router
}

func writeDeepSeekIngressUpload(t *testing.T, name string, data []byte, repeated bool) (string, *bytes.Buffer) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if name == "note.pdf" {
		require.NoError(t, writer.WriteField("purpose", "text_recognition"))
	}
	part, err := writer.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	if repeated {
		part, err = writer.CreateFormFile("file", name)
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return writer.FormDataContentType(), &body
}

func TestDeepSeekIngressRejectsDuplicateFieldsAcrossToolRoutes(t *testing.T) {
	router := newDeepSeekIngressRouter(t, config.RunModeSimple, nil)
	for _, tc := range []struct{ tool, field, json, filename string }{
		{tool: "search", field: "query", json: `{"query":"test","query":"test"}`},
		{tool: "fetch", field: "url", json: `{"url":"","url":""}`},
		{tool: "tts", field: "text", json: `{"text":"test","text":"test"}`},
		{tool: "ocr", field: "file", filename: "note.pdf"},
		{tool: "asr", field: "file", filename: "speech.wav"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			var body io.Reader = strings.NewReader(tc.json)
			contentType := "application/json"
			if tc.filename != "" {
				contentType, body = writeDeepSeekIngressUpload(t, tc.filename, []byte("fixture"), true)
			}
			req := httptest.NewRequest(http.MethodPost, "/v1/tools/"+tc.tool, body)
			req.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			var response struct {
				Error struct{ Type, Message string }
			}
			dec := json.NewDecoder(w.Body)
			require.NoError(t, dec.Decode(&response))
			require.Equal(t, "invalid_request_error", response.Error.Type)
			require.Contains(t, response.Error.Message, `"`+tc.field+`"`)
			require.ErrorIs(t, dec.Decode(&response), io.EOF, "the router writes one rejection")
		})
	}
}

func TestDeepSeekIngressPreservesValidUploads(t *testing.T) {
	router := newDeepSeekIngressRouter(t, config.RunModeSimple, nil)
	for _, tc := range []struct{ tool, filename, data string }{
		{"ocr", "note.pdf", "%PDF-1.4\n"},
		{"asr", "speech.wav", "RIFF\x28\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x04\x00\x00\x00\x00\x00\x00\x00"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			contentType, body := writeDeepSeekIngressUpload(t, tc.filename, []byte(tc.data), false)
			req := httptest.NewRequest(http.MethodPost, "/v1/tools/"+tc.tool, body)
			req.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusUnauthorized, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "user required", "the handler reached the subject check after parsing the upload")
		})
	}
}

type deepSeekIngressEmptyBalance struct{ service.BillingCache }

func (deepSeekIngressEmptyBalance) GetUserBalance(context.Context, int64) (float64, error) {
	return 0, nil
}

type deepSeekIngressWatchedBody struct{ reads int }

func (b *deepSeekIngressWatchedBody) Read([]byte) (int, error) {
	b.reads++
	return 0, io.EOF
}

func TestDeepSeekIngressRejectsUnfundedUploadBeforeReading(t *testing.T) {
	router := newDeepSeekIngressRouter(t, config.RunModeStandard, deepSeekIngressEmptyBalance{})
	body := &deepSeekIngressWatchedBody{}
	req := httptest.NewRequest(http.MethodPost, "/v1/tools/ocr", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=fixture")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Zero(t, body.reads)
}

func TestDeepSeekIngressAppliesToolBodyLimitBeforeValidation(t *testing.T) {
	router := newDeepSeekIngressRouter(t, config.RunModeSimple, nil)
	body := `{"query":"test","query":"test"}` + strings.Repeat(" ", int(service.DeepSeekToolMaxBody("search")))
	req := httptest.NewRequest(http.MethodPost, "/v1/tools/search", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
}

func TestDeepSeekChatIngressRejectsOnceBeforeToolHandling(t *testing.T) {
	router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(service.PlatformDeepseek, false))
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"fixture","tools":[],"tools":[]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	var response struct {
		Error struct{ Type, Message string }
	}
	dec := json.NewDecoder(w.Body)
	require.NoError(t, dec.Decode(&response))
	require.Equal(t, "invalid_request_error", response.Error.Type)
	require.Contains(t, response.Error.Message, `"tools"`)
	require.ErrorIs(t, dec.Decode(&response), io.EOF)
}

func TestDeepSeekChatIngressRejectsStandaloneToolLabels(t *testing.T) {
	for _, tc := range []struct {
		path, operation, model string
		whitelist              []string
		anthropic              bool
	}{
		{"/v1/chat/completions", "search", "deepseek-tools-search", nil, false},
		{"/chat/completions", "fetch", " DEEPSEEK-TOOLS-FETCH ", []string{"deepseek-*"}, false},
		{"/v1/responses", "ocr", "deepseek-tools-ocr", []string{"deepseek-flash"}, false},
		{"/responses", "asr", "deepseek-tools-asr", nil, false},
		{"/backend-api/codex/responses", "tts", "deepseek-tools-tts", nil, false},
		{"/v1/messages", "tts", "deepseek-tools-tts", []string{"deepseek-tools-tts"}, true},
		{"/v1/messages/count_tokens", "asr", "deepseek-tools-asr", nil, true},
		{"/messages/count_tokens", "fetch", "deepseek-tools-fetch", nil, true},
		{"/v1/responses/input_tokens", "search", "deepseek-tools-search", nil, false},
		{"/responses/compact", "search", "deepseek-tools-search", nil, false},
		{"/backend-api/codex/responses/compact", "search", "deepseek-tools-search", nil, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(service.PlatformDeepseek, tc.whitelist != nil, tc.whitelist...))
			body, err := json.Marshal(map[string]string{"model": tc.model})
			require.NoError(t, err)
			w := requestDeepSeekChatIngress(router, tc.path, string(body))
			require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
			var response struct {
				Type  string
				Error struct{ Type, Code, Message string }
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
			if tc.anthropic {
				require.Equal(t, "error", response.Type)
				require.Equal(t, "not_found_error", response.Error.Type)
			} else {
				require.Equal(t, "invalid_request_error", response.Error.Type)
				require.Equal(t, "model_not_found", response.Error.Code)
			}
			require.Contains(t, response.Error.Message, "POST /v1/tools/"+tc.operation)
		})
	}
}

func TestDeepSeekChatIngressDoesNotTreatOtherModelsAsTools(t *testing.T) {
	for _, tc := range []struct{ path, platform, model string }{
		{"/v1/chat/completions", service.PlatformDeepseek, "deepseek-flash"},
		{"/v1/chat/completions", service.PlatformDeepseek, "deepseek-fetch"},
		{"/v1/chat/completions", service.PlatformDeepseek, "deepseek-tools-experimental"},
		{"/v1/chat/completions", service.PlatformOpenAI, "deepseek-tools-search"},
		{"/antigravity/v1/messages", service.PlatformDeepseek, "deepseek-tools-search"},
	} {
		t.Run(tc.path+"/"+tc.platform+"/"+tc.model, func(t *testing.T) {
			router := newGatewayRoutesTestRouterWithGroup(allowlistGroup(tc.platform, false))
			// The duplicated field proves that a normal request reaches the existing
			// validator, before this router fixture needs real forwarding services.
			w := requestDeepSeekChatIngress(router, tc.path, `{"model":"`+tc.model+`","stream":false,"stream":false}`)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "more than once")
		})
	}
}

func requestDeepSeekChatIngress(router *gin.Engine, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestDeepSeekImageSearchIngress(t *testing.T) {
	router := newDeepSeekIngressRouter(t, config.RunModeSimple, nil)
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"image_without_query", `{"type":"image_to_image","image":{"url":"https://example.com/image.jpg"}}`, 401},
		{"duplicate_nested", `{"type":"image_to_image","image":{"url":"https://example.com/a","URL":"https://example.com/b"}}`, 400},
		{"conflicting_type", `{"type":"text","query":"x","type":"text_to_image"}`, 400},
		{"long_search", `{"query":"` + strings.Repeat("文", 10000) + `","type":"text_to_image"}`, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := requestDeepSeekChatIngress(router, "/v1/tools/search", tc.body)
			require.Equal(t, tc.status, w.Code)
			if tc.status == 401 {
				require.Contains(t, w.Body.String(), "user required")
			} else {
				require.Contains(t, w.Body.String(), "more than once")
			}
		})
	}
}
