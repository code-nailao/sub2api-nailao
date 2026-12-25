package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAutomationRoutesMaintainStepUpAndRestrictedAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := &AccountHandler{}
	called := 0
	handler.RegisterSourcesAutomation(router.Group("/ops-automation"), func(ctx *gin.Context) {
		called++
		ctx.AbortWithStatus(http.StatusUnauthorized)
	})
	for _, endpoint := range []struct{ method, path string }{
		{http.MethodPut, "/config"},
		{http.MethodPost, "/plans"},
		{http.MethodPost, "/plans/1/cancel"},
		{http.MethodPost, "/plans/1/restore"},
	} {
		req := httptest.NewRequest(endpoint.method, "/ops-automation"+endpoint.path, nil)
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, http.StatusUnauthorized, out.Code)
	}
	require.Equal(t, 4, called)
	for _, endpoint := range []struct{ method, path string }{
		{http.MethodGet, "/config"},
		{http.MethodGet, "/options"},
		{http.MethodGet, "/accounts"},
		{http.MethodGet, "/plans"},
		{http.MethodGet, "/audit"},
		{http.MethodPost, "/plans/preview"},
	} {
		req := httptest.NewRequest(endpoint.method, "/ops-automation"+endpoint.path, nil)
		req = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{}))
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, http.StatusForbidden, out.Code)
		require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
	}
	require.Equal(t, 4, called)
}

func TestAutomationInputRejectsUnrecognizedActions(t *testing.T) {
	for _, body := range []string{`{"confirm":true,"confirm_cost":true}`, `{"confirm":true} {}`, `{"confirm":`,
		`{"confirm":true,"extra":"` + strings.Repeat("x", 32<<10) + `"}`} {
		out := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(out)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		var input struct {
			Confirm bool `json:"confirm"`
		}
		require.False(t, automationJSON(ctx, &input))
		require.Equal(t, http.StatusBadRequest, out.Code)
	}
}
