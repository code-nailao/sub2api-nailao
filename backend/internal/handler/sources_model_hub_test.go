//go:build unit

package handler

import (
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestModelHubHttpReceiptIsolation(t *testing.T) {
	task := &service.HubTask{ID: "hub_local", UserID: 3, KeyID: 4, GroupID: 5, AccountID: 6, UpstreamID: "private-job", AccountRef: "private-ref", PollOrigin: "private-origin", Reason: "private-reason", Outputs: 2, Result: "completed", Cost: "1", Actual: 2, Hold: 3}
	for _, state := range []string{"reserved", "sending", "running", "review", "released", "settled"} {
		task.State = state
		if state == "released" {
			task.Result = "failed"
		} else {
			task.Result = "completed"
		}
		view := hubVideoView(task)
		require.Equal(t, "hub_local", view["id"])
		data, err := json.Marshal(view)
		require.NoError(t, err)
		for _, hidden := range []string{"private-", "user_id", "account_id", "key_id", "cost", "group_id", "upstream_id"} {
			require.NotContains(t, string(data), hidden)
		}
		if state == "settled" {
			require.Equal(t, []string{"/v1/videos/hub_local/content?index=0", "/v1/videos/hub_local/content?index=1"}, view["urls"])
		} else {
			require.NotContains(t, view, "urls")
		}
	}
	task.Result = "failed"
	v := hubVideoView(task)
	require.Equal(t, 2.0, v["charged_credits"])
	require.Equal(t, "failed", v["status"])
	require.NotContains(t, v, "urls")
}

func TestModelHubExplicitRoutesNoFallback(t *testing.T) {
	cleanup := service.SetHubBindings([]service.HubBinding{{GroupID: 12, AccountIDs: []int64{9}}})
	defer cleanup()
	for _, id := range []int64{12, 13} {
		w := httptest.NewRecorder()
		engine := gin.New()
		engine.Use(func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{GroupID: &id, Group: &service.Group{ID: id}})
		})
		engine.Use((&OpenAIGatewayHandler{}).HandleModelHub)
		engine.POST("/v1/chat/completions", func(c *gin.Context) { c.Status(204) })
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
		if id == 12 {
			require.Equal(t, 404, w.Code)
		} else {
			require.Equal(t, 204, w.Code)
		}
	}
}

func TestModelHubReviewListIsPrivate(t *testing.T) {
	for _, role := range []string{service.RoleUser, service.RoleAdmin} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		c.Set(string(middleware.ContextKeyUserRole), role)
		(&OpenAIGatewayHandler{}).HubReviewList(c)
		if role == service.RoleUser {
			require.Equal(t, 403, w.Code)
		} else {
			require.JSONEq(t, `{"code":0,"message":"success","data":{"items":[],"next_cursor":""}}`, w.Body.String())
		}
	}
}
