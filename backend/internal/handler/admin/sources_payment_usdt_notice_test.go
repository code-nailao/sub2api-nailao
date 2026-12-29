//go:build unit

package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSettingHandlerUSDTTransferNotice(t *testing.T) {
	repo := &settingHandlerRepoStub{values: map[string]string{service.SettingOrderTimeoutMinutes: "17"}}
	settings := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	handler := NewSettingHandler(settings, nil, nil, nil, service.NewPaymentConfigService(nil, repo, nil), nil, nil)
	request := func(body string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		if body == "" {
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
			handler.GetSettings(c)
		} else {
			c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			handler.UpdateSettings(c)
		}
		require.Equal(t, status, rec.Code)
		if status != http.StatusOK {
			return ""
		}
		var resp struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Contains(t, resp.Data, "payment_usdt_transfer_notice")
		return resp.Data["payment_usdt_transfer_notice"].(string)
	}
	const tmpl = "Use the checkout amount within {minutes} minutes"
	require.Empty(t, request("", http.StatusOK))
	require.Equal(t, tmpl, request(`{"payment_usdt_transfer_notice":"Use the checkout amount within {minutes} minutes"}`, http.StatusOK))
	require.Equal(t, tmpl, request("", http.StatusOK))
	request(`{"payment_usdt_transfer_notice":"{wrong}","payment_order_timeout_minutes":13}`, http.StatusBadRequest)
	require.Equal(t, "17", repo.values[service.SettingOrderTimeoutMinutes])
	require.Equal(t, tmpl, request(`{"payment_order_timeout_minutes":12}`, http.StatusOK))
	require.Empty(t, request(`{"payment_usdt_transfer_notice":""}`, http.StatusOK))
	require.Empty(t, request("", http.StatusOK))
}
