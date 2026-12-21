//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestImageDeliveryRecoveryAfterCharge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const route = "/v1/images/tasks/:task_id/recover"
	for _, tc := range []struct {
		name, path string
		alter      func(*service.APIKey)
		status     int
	}{
		{"current owner", route, nil, 200},
		{"short route", "/images/tasks/:task_id/recover", nil, 200},
		{"new submission", "/v1/images/generations/async", nil, 429},
		{"unregistered suffix", route + "/extra", nil, 429},
		{"expired", route, func(key *service.APIKey) { t0 := time.Now().Add(-time.Hour); key.ExpiresAt = &t0 }, 403},
		{"key disabled", route, func(key *service.APIKey) { key.Status = "inactive" }, 401},
		{"user disabled", route, func(key *service.APIKey) { key.User.Status = "disabled" }, 401},
		{"group disabled", route, func(key *service.APIKey) { key.Group.Status = "inactive" }, 403},
		{"group no longer allowed", route, func(key *service.APIKey) { key.Group.IsExclusive = true }, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := &service.Group{ID: 22, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, SubscriptionType: service.SubscriptionTypeStandard}
			key := &service.APIKey{ID: 3, UserID: 7, Key: "fixture-image", Status: service.StatusAPIKeyQuotaExhausted, Quota: 1, QuotaUsed: 1, GroupID: &group.ID, Group: group, User: &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive}}
			if tc.alter != nil {
				tc.alter(key)
			}
			repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { return key, nil }}
			cfg := &config.Config{RunMode: config.RunModeStandard}
			router := gin.New()
			svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			router.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
			router.POST(tc.path, func(c *gin.Context) {
				require.True(t, IsImageDeliveryRecovery(c))
				got, ok := GetAPIKeyFromContext(c)
				require.True(t, ok)
				require.Equal(t, key.ID, got.ID)
				c.Status(http.StatusOK)
			})
			req := httptest.NewRequest(http.MethodPost, strings.ReplaceAll(tc.path, ":task_id", "imgtask_test"), nil)
			req.Header.Set("Authorization", "Bearer "+key.Key)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
		})
	}
}
