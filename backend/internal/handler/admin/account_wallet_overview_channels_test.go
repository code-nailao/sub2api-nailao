package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type overviewChannelHandlerAccounts struct {
	service.AccountRepository
	budget time.Duration
}

func (r *overviewChannelHandlerAccounts) GetByIDs(ctx context.Context, _ []int64) ([]*service.Account, error) {
	deadline, _ := ctx.Deadline()
	r.budget = time.Until(deadline)
	return []*service.Account{{ID: 1, Concurrency: 8, Name: "fixture account", Type: service.AccountTypeAPIKey, Platform: service.PlatformOpenAI,
		Credentials: map[string]any{"api_key": "fixture-key"}, Extra: map[string]any{"wallet": "fixture-extra"}}}, nil
}

type overviewChannelHandlerUsage struct {
	service.UsageLogRepository
	queries int
	delay   time.Duration
}

func (r *overviewChannelHandlerUsage) GetAccountWindowStatsBatch(ctx context.Context, _ []int64, _ time.Time) (map[int64]*usagestats.AccountStats, error) {
	r.queries++
	if r.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, errors.New("fixture driver cancellation")
		case <-time.After(r.delay):
		}
	}
	return map[int64]*usagestats.AccountStats{1: {}}, nil
}

func TestWalletOverviewChannelMetricsHandlerShapeAndOptionalUsage(t *testing.T) {
	accounts := &overviewChannelHandlerAccounts{}
	usage := &overviewChannelHandlerUsage{}
	h := &AccountHandler{walletOverview: service.NewWalletOverviewService(accounts, nil, nil, usage, nil)}
	for _, tc := range []struct {
		body      string
		wantUsage any
		queries   int
		budget    time.Duration
	}{
		{body: `{"account_ids":[1]}`, wantUsage: map[string]any{"requests": float64(0), "tokens": float64(0), "cost": float64(0), "standard_cost": float64(0), "user_cost": float64(0)}, queries: 1, budget: 35 * time.Second},
		{body: `{"account_ids":[1],"include_usage":false}`, queries: 1, budget: 10 * time.Second},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/channels", strings.NewReader(tc.body))
		h.GetWalletOverviewChannels(c)
		require.Equal(t, http.StatusOK, rec.Code)
		var payload struct {
			Data struct {
				Channels []map[string]any `json:"channels"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
		require.Equal(t, []map[string]any{{"account_id": float64(1), "concurrency": float64(8), "current_concurrency": nil, "usage": tc.wantUsage}}, payload.Data.Channels)
		require.Equal(t, tc.queries, usage.queries)
		require.InDelta(t, tc.budget.Seconds(), accounts.budget.Seconds(), 1)
	}
}

func TestWalletOverviewChannelMetricsHandlerUsageTimeout(t *testing.T) {
	for _, delay := range []time.Duration{12 * time.Second, 31 * time.Second} {
		t.Run(delay.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				usage := &overviewChannelHandlerUsage{delay: delay}
				h := &AccountHandler{walletOverview: service.NewWalletOverviewService(&overviewChannelHandlerAccounts{}, nil, nil, usage, nil)}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/channels", strings.NewReader(`{"account_ids":[1],"include_usage":true}`))
				started := time.Now()
				h.GetWalletOverviewChannels(c)
				require.Equal(t, min(delay, 30*time.Second), time.Since(started))
				require.Equal(t, 1, usage.queries)
				require.Equal(t, http.StatusOK, rec.Code)
				var payload struct {
					Data service.WalletOverviewChannels `json:"data"`
				}
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
				require.Len(t, payload.Data.Channels, 1)
				channel := payload.Data.Channels[0]
				if delay < 30*time.Second {
					require.NotNil(t, channel.Usage)
					require.False(t, channel.UsageError)
					require.Empty(t, channel.UsageErrorReason)
				} else {
					require.Nil(t, channel.Usage)
					require.True(t, channel.UsageError)
					require.Equal(t, "timeout", channel.UsageErrorReason)
					require.NotContains(t, rec.Body.String(), "fixture driver")
				}
			})
		})
	}
}

func TestWalletOverviewChannelMetricsHandlerRejectsRestrictedKeys(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	request := httptest.NewRequest(http.MethodPost, "/channels", strings.NewReader(`{"account_ids":[1]}`))
	c.Request = request.WithContext(adminaccess.WithPrincipal(request.Context(), &adminaccess.Principal{}))
	(&AccountHandler{}).GetWalletOverviewChannels(c)
	require.Equal(t, http.StatusForbidden, rec.Code)
}
