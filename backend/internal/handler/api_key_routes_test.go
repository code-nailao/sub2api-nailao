//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type routeHandlerKeys struct {
	service.APIKeyRepository
	key service.APIKey
}

func (r *routeHandlerKeys) Create(_ context.Context, key *service.APIKey) error {
	key.ID = 1
	r.key = *key
	return nil
}

func (r *routeHandlerKeys) Update(_ context.Context, key *service.APIKey, _ service.APIKeyUpdateFields) error {
	r.key = *key
	return nil
}

func (r *routeHandlerKeys) GetByID(context.Context, int64) (*service.APIKey, error) {
	key := r.key
	return &key, nil
}

func (r *routeHandlerKeys) ListByUserID(context.Context, int64, pagination.PaginationParams, service.APIKeyListFilters) ([]service.APIKey, *pagination.PaginationResult, error) {
	return []service.APIKey{r.key}, &pagination.PaginationResult{Total: 1}, nil
}

type routeHandlerGroups struct {
	service.GroupRepository
	groups []service.Group
}

func (r *routeHandlerGroups) ListActive(context.Context) ([]service.Group, error) {
	return r.groups, nil
}

func (r *routeHandlerGroups) GetByID(_ context.Context, id int64) (*service.Group, error) {
	for i := range r.groups {
		if r.groups[i].ID == id {
			return &r.groups[i], nil
		}
	}
	return nil, service.ErrGroupNotFound
}

func TestSourcesAPIKeyRoutesHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	keys := &routeHandlerKeys{}
	owner := &userHandlerRepoStub{user: &service.User{ID: 7, Status: service.StatusActive}}
	groups := &routeHandlerGroups{groups: []service.Group{
		{ID: 2, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard},
		{ID: 4, Hydrated: true, Platform: service.PlatformOpenAI, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard},
	}}
	h := NewAPIKeyHandler(service.NewAPIKeyService(keys, owner, groups, nil, nil, nil, &config.Config{}))
	call := func(method, body string, fn gin.HandlerFunc, status int) json.RawMessage {
		t.Helper()
		rr := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rr)
		ctx.Request = httptest.NewRequest(method, "/api/v1/keys", strings.NewReader(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Params = gin.Params{{Key: "id", Value: "1"}}
		ctx.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: owner.user.ID})
		fn(ctx)
		require.Equal(t, status, rr.Code)
		var response struct{ Data json.RawMessage }
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
		return response.Data
	}
	check := func(data json.RawMessage, mode string, ids ...int64) {
		t.Helper()
		var key dto.APIKey
		require.NoError(t, json.Unmarshal(data, &key))
		require.Equal(t, mode, key.RouteMode)
		require.Equal(t, ids, key.GroupIDs)
		require.NotNil(t, key.GroupID)
		require.NotNil(t, key.Group)
		require.Equal(t, ids[0], *key.GroupID)
		require.Equal(t, ids[0], key.Group.ID)
	}
	check(call(http.MethodPost, `{"name":"test","group_ids":[4,2]}`, h.Create, http.StatusOK), "smart", 4, 2)
	var page struct{ Items []json.RawMessage }
	require.NoError(t, json.Unmarshal(call(http.MethodGet, "", h.List, http.StatusOK), &page))
	require.Len(t, page.Items, 1)
	check(page.Items[0], "smart", 4, 2)
	check(call(http.MethodPut, `{"name":"edit","group_id":4}`, h.Update, http.StatusOK), "smart", 4, 2)
	call(http.MethodPut, `{"group_ids":[2,2]}`, h.Update, http.StatusBadRequest)
	call(http.MethodPut, `{"group_id":4,"group_ids":[2,4]}`, h.Update, http.StatusBadRequest)
	call(http.MethodPut, `{"group_ids":[4,9]}`, h.Update, http.StatusForbidden)
	check(call(http.MethodGet, "", h.GetByID, http.StatusOK), "smart", 4, 2)
	check(call(http.MethodPut, `{"group_ids":[2,4]}`, h.Update, http.StatusOK), "smart", 2, 4)
	check(call(http.MethodPut, `{"group_ids":[],"group_id":2}`, h.Update, http.StatusOK), "single", 2)
	require.Nil(t, keys.key.RouteGroupIDs)

	// A legacy/admin write can replace the primary without rewriting a stale in-memory route.
	keys.key.RouteGroupIDs = []int64{4, 2}
	check(call(http.MethodGet, "", h.GetByID, http.StatusOK), "single", 2)
	keys.key.GroupID, keys.key.Group = nil, nil
	var unbound dto.APIKey
	require.NoError(t, json.Unmarshal(call(http.MethodGet, "", h.GetByID, http.StatusOK), &unbound))
	require.Equal(t, "none", unbound.RouteMode)
	require.Equal(t, []int64{}, unbound.GroupIDs)
}
