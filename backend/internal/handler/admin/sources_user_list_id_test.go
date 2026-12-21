//go:build unit

package admin

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type userListLoadCache struct{ service.ConcurrencyCache }

func (userListLoadCache) GetUsersLoadBatch(_ context.Context, users []service.UserWithConcurrency) (map[int64]*service.UserLoadInfo, error) {
	return map[int64]*service.UserLoadInfo{users[0].ID: {CurrentConcurrency: 2}}, nil
}

func TestAdminUserListExactID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, restricted := range []bool{false, true} {
		svc := &stubAdminService{users: []service.User{{ID: math.MaxInt64, Notes: "fixture"}}}
		h := NewUserHandler(svc, service.NewConcurrencyService(userListLoadCache{}), nil, nil, nil, nil, nil)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?user_id=9223372036854775807"+
			"&search=fixture&attr[1]=test&page_size=1&include_subscriptions=true", nil)
		if restricted {
			principal := &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"users.read"}}}
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
		}
		h.List(c)

		require.Equal(t, http.StatusOK, w.Code)
		filters := svc.lastListUsers.filters
		require.Equal(t, int64(math.MaxInt64), filters.UserID)
		require.Equal(t, "fixture", filters.Search)
		require.Equal(t, "test", filters.Attributes[1])
		require.False(t, filters.IncludeDeleted)
		require.NotNil(t, filters.IncludeSubscriptions)
		require.Equal(t, !restricted, *filters.IncludeSubscriptions)
		data := gjson.GetBytes(w.Body.Bytes(), "data")
		require.EqualValues(t, 1, data.Get("total").Int())
		require.EqualValues(t, 1, data.Get("page_size").Int())
		item := data.Get("items.0")
		require.Equal(t, int64(math.MaxInt64), item.Get("id").Int())
		if restricted {
			require.False(t, item.Get("notes").Exists())
			require.False(t, item.Get("current_concurrency").Exists())
		} else {
			require.Equal(t, "fixture", item.Get("notes").String())
			require.EqualValues(t, 2, item.Get("current_concurrency").Int())
		}
	}
}

func TestAdminUserListNumericSearchWithoutID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &stubAdminService{}
	h := NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?search=123", nil)
	h.List(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Zero(t, svc.lastListUsers.filters.UserID)
	require.Equal(t, "123", svc.lastListUsers.filters.Search)
}

func TestAdminUserListRejectsInvalidID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, query := range []string{
		"user_id", "user_id=", "user_id=0", "user_id=-1", "user_id=abc", "user_id=1.5",
		"user_id=%201", "user_id=%2B1", "user_id=9223372036854775808", "user_id=%ZZ",
		"user_id=1&user_id=2", "user_id=1&user_id=1", "user_id=1&user_id=", "user_id=1,2",
	} {
		t.Run(query, func(t *testing.T) {
			svc := &stubAdminService{}
			h := NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?"+query, nil)
			h.List(c)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Zero(t, svc.lastListUsers.calls)
		})
	}
}
