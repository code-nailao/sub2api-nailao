package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestModelHubDedicatedRoutes(t *testing.T) {
	router := newGatewayRoutesTestRouter()
	for _, endpoint := range []string{"decisions", "rerank", "audio/speech", "audio/transcriptions"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/"+endpoint, nil))
		require.Equal(t, 404, w.Code)
		require.Contains(t, w.Body.String(), "Endpoint unavailable")
	}
	restore := service.SetHubBindings([]service.HubBinding{{GroupID: 1, AccountIDs: []int64{1}}})
	defer restore()
	for _, endpoint := range []string{"videos", "images/generations", "messages", "responses", "embeddings", "systemone", "chat/completions", "tools/tts"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/"+endpoint, nil))
		if endpoint == "tools/tts" {
			require.Equal(t, http.StatusForbidden, w.Code)
			require.Contains(t, w.Body.String(), "deepseek_tool_error")
			continue
		}
		require.Equal(t, 404, w.Code, endpoint)
		require.Contains(t, w.Body.String(), "Endpoint unavailable")
	}
}
