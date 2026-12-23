//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type keyGroupHandlerRepo struct {
	routeHandlerGroups
	change service.GroupRateChange
}

func (r *keyGroupHandlerRepo) LatestGroupRateChanges(context.Context, int64, []int64, time.Time) (map[int64]service.GroupRateChange, error) {
	return map[int64]service.GroupRateChange{8: r.change}, nil
}

func TestKeyGroupSignalsAvailableGroups(t *testing.T) {
	created := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	groups := &keyGroupHandlerRepo{change: service.GroupRateChange{PreviousRate: 1, CurrentRate: 0.9, ChangedAt: created.Add(time.Minute)}}
	groups.groups = []service.Group{
		{ID: 4, Name: "Hidden", IsExclusive: true, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, CreatedAt: created},
		{ID: 3, Name: "Original", I18n: domain.GroupI18n{"en": {Name: "Localized"}}, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, CreatedAt: created},
		{ID: 2, Name: "Existing", Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, CreatedAt: created.Add(-72 * time.Hour), UpdatedAt: created},
		{ID: 8, Name: "Adjusted", RateMultiplier: 0.9, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard, CreatedAt: created},
	}
	owner := &userHandlerRepoStub{user: &service.User{ID: 7, Status: service.StatusActive}}
	h := NewAPIKeyHandler(service.NewAPIKeyService(nil, owner, groups, &progressSnapshotRepo{}, nil, nil, &config.Config{}))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/groups/available", nil)
	c.Request.Header.Set("Accept-Language", "en")
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: owner.user.ID})
	h.GetAvailableGroups(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	var resp struct{ Data []map[string]any }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data, 3)
	require.Equal(t, "Localized", resp.Data[0]["name"])
	require.NotContains(t, resp.Data[0], "i18n")
	require.Equal(t, true, resp.Data[0]["is_new"])
	require.Equal(t, created.Format(time.RFC3339), resp.Data[0]["launched_at"])
	require.NotContains(t, resp.Data[0], "recent_rate_change")
	require.Equal(t, "Existing", resp.Data[1]["name"])
	require.NotContains(t, resp.Data[1], "is_new")
	require.NotContains(t, resp.Data[1], "launched_at")
	require.NotContains(t, resp.Data[1], "recent_rate_change")
	require.NotContains(t, resp.Data[2], "is_new")
	require.NotContains(t, resp.Data[2], "launched_at")
	require.Equal(t, map[string]any{
		"previous_rate": 1.0, "current_rate": 0.9, "changed_at": groups.change.ChangedAt.Format(time.RFC3339),
	}, resp.Data[2]["recent_rate_change"])
}
