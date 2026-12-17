//go:build unit

package handler

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSettingHandler_SupportModesPersistenceAndInjection(t *testing.T) {
	ctx := t.Context()
	client := newConsoleSettingsClient(t)
	repo := repository.NewSettingRepository(client)
	require.NoError(t, repo.SetMultiple(ctx, map[string]string{
		service.SettingKeyTicketDailyLimit: "7",
		service.SettingPaymentEnabled:      "false",
	}))

	check := func(invoice, ticket string) {
		t.Helper()
		reader := service.NewSettingService(repository.NewSettingRepository(client), &config.Config{})
		adminReader := admin.NewSettingHandler(reader, nil, nil, nil, nil, nil, nil)
		settings := consoleSettingsRequest(t, http.MethodGet, "/api/v1/admin/settings", "", adminReader.GetSettings)
		public := consoleSettingsRequest(t, http.MethodGet, "/api/v1/settings/public", "", NewSettingHandler(reader, "").GetPublicSettings)
		payload, err := reader.GetPublicSettingsForInjection(ctx)
		require.NoError(t, err)
		injected, err := json.Marshal(payload)
		require.NoError(t, err)
		for _, data := range []gjson.Result{settings, public, gjson.ParseBytes(injected)} {
			require.Equal(t, invoice, data.Get("invoice_mode").String())
			require.Equal(t, ticket, data.Get("ticket_mode").String())
			require.Equal(t, "false", data.Get("payment_enabled").Raw)
		}
		require.Equal(t, "7", settings.Get("ticket_daily_limit").Raw)
		require.False(t, public.Get("ticket_daily_limit").Exists())
		require.False(t, gjson.GetBytes(injected, "ticket_daily_limit").Exists())
	}

	check("enabled", "enabled")
	writer := admin.NewSettingHandler(service.NewSettingService(repo, &config.Config{}), nil, nil, nil, nil, nil, nil)
	consoleSettingsRequest(t, http.MethodPut, "/api/v1/admin/settings", `{"invoice_mode":"paused","ticket_mode":"disabled"}`, writer.UpdateSettings)
	check("paused", "disabled")
	consoleSettingsRequest(t, http.MethodPut, "/api/v1/admin/settings", `{"invoice_mode":"enabled"}`, writer.UpdateSettings)
	check("enabled", "disabled")
}
