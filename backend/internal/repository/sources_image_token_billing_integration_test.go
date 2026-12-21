//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Exercise authentication projection and the real deduplicated wallet write,
// not just the image cost calculator. The route's frozen text rate deliberately
// differs from both the group default and the independent image rate.
func TestSourcesImageTokenRatesSurviveAuthAndSettlement(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	const model = "gpt-image-2"
	input, output, cache := 5e-6, 12e-6, 2e-6
	imageIn, imageOut, price8K := 8e-6, 30e-6, .25
	const textRate, imageRate = .4, 1.5
	group := &service.Group{
		Name: "mixed-image-" + uuid.NewString(), Platform: service.PlatformOpenAI,
		Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard,
		RateMultiplier: 1, AllowImageGeneration: true, ImageRateIndependent: true,
		ImageRateMultiplier: imageRate, ImagePrice8K: &price8K,
		ModelPricing: []service.ChannelModelPricing{{
			Platform: service.PlatformOpenAI, Models: []string{model}, BillingMode: service.BillingModeToken,
			InputPrice: &input, OutputPrice: &output, CacheReadPrice: &cache,
			ImageInputPrice: &imageIn, ImageOutputPrice: &imageOut,
		}},
	}
	require.NoError(t, NewGroupRepository(client, integrationDB).Create(ctx, group))
	user := mustCreateUser(t, client, &service.User{Balance: 1})
	key := mustCreateApiKey(t, client, &service.APIKey{Key: uuid.NewString(), UserID: user.ID, GroupID: &group.ID, Quota: 1})
	account := mustCreateAccount(t, client, &service.Account{
		Name: "mixed-image-" + uuid.NewString(), Platform: group.Platform, Type: service.AccountTypeAPIKey,
	})
	// The wallet repository commits its own transaction. Remove only these
	// synthetic rows so later aggregate tests do not see this request.
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, step := range []struct {
			query string
			id    int64
		}{
			{"DELETE FROM usage_logs WHERE api_key_id=$1", key.ID},
			{"DELETE FROM usage_billing_dedup WHERE api_key_id=$1", key.ID},
			{"DELETE FROM api_keys WHERE id=$1", key.ID},
			{"DELETE FROM users WHERE id=$1", user.ID},
			{"DELETE FROM accounts WHERE id=$1", account.ID},
			{"DELETE FROM groups WHERE id=$1", group.ID},
			{"DELETE FROM scheduler_outbox WHERE group_id=$1", group.ID},
		} {
			_, err := integrationDB.ExecContext(cleanup, step.query, step.id)
			require.NoError(t, err)
		}
	})
	projected, err := NewAPIKeyRepository(client, integrationDB).GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.NotNil(t, projected.Group)
	require.Equal(t, &price8K, projected.Group.ImagePrice8K)
	require.True(t, projected.Group.ImageRateIndependent)
	require.NoError(t, projected.Group.FreezeSmartRouteRate(user.ID, textRate))
	cfg := &config.Config{}
	billing := service.NewBillingService(cfg, nil)
	gateway := service.NewOpenAIGatewayService(
		nil, NewUsageLogRepository(client, integrationDB), NewUsageBillingRepository(client, integrationDB),
		NewUserRepository(client, integrationDB), nil, nil, nil, cfg, nil, nil, billing, nil, nil, nil,
		&service.DeferredService{}, nil, nil, service.NewModelPricingResolver(nil, billing), nil, nil, nil, nil,
	)
	t.Cleanup(gateway.CloseOpenAIWSPool)
	reqID := uuid.NewString()
	for range 2 {
		require.NoError(t, gateway.RecordUsage(ctx, &service.OpenAIRecordUsageInput{
			APIKey: projected, User: user, Account: account, APIKeyService: &service.APIKeyService{},
			Result: &service.OpenAIForwardResult{
				RequestID: reqID, Model: model, ImageCount: 1, ImageEndpoint: true,
				Usage: service.OpenAIUsage{
					InputTokens: 160, CacheReadInputTokens: 10, ImageInputTokens: 100,
					OutputTokens: 520, ImageOutputTokens: 500,
				},
			},
		}))
	}
	text := 50*input + 20*output + 10*cache
	images := 100*imageIn + 500*imageOut
	want := text*textRate + images*imageRate
	var balance, quota, total, actual, rate float64
	var count int
	require.NoError(t, integrationDB.QueryRowContext(ctx,
		"SELECT balance, quota_used FROM users u JOIN api_keys k ON k.user_id = u.id WHERE k.id = $1", key.ID).Scan(&balance, &quota))
	require.InDelta(t, 1-want, balance, 1e-8)
	require.InDelta(t, want, quota, 1e-8)
	require.NoError(t, integrationDB.QueryRowContext(ctx,
		"SELECT COUNT(*), SUM(total_cost), SUM(actual_cost), MAX(rate_multiplier) FROM usage_logs WHERE api_key_id = $1 AND request_id = $2",
		key.ID, reqID).Scan(&count, &total, &actual, &rate))
	require.Equal(t, 1, count)
	require.InDelta(t, text+images, total, 1e-8)
	require.InDelta(t, want, actual, 1e-8)
	require.InDelta(t, imageRate, rate, 1e-8)
}
