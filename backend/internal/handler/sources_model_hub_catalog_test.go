//go:build unit

package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelHubCatalogAdminOnly(t *testing.T) {
	h := &OpenAIGatewayHandler{modelHub: &service.ModelHub{}}
	request := func(method, role, id, body string, scoped bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
		c.Params = gin.Params{{Key: "id", Value: id}}
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		if scoped {
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
		}
		switch method {
		case http.MethodGet:
			h.HubGroups(c)
		case http.MethodPost:
			h.HubSync(c)
		case http.MethodPut:
			h.HubSave(c)
		}
		return w
	}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut} {
		for _, role := range []string{"", service.RoleUser, service.RoleAdmin} {
			w := request(method, role, "1", "", role == service.RoleAdmin)
			require.Equal(t, http.StatusForbidden, w.Code)
		}
	}
	w := request(http.MethodGet, service.RoleAdmin, "", "", false)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"code":0,"message":"success","data":[]}`, w.Body.String())
	require.Equal(t, http.StatusBadRequest, request(http.MethodPost, service.RoleAdmin, "-1", "", false).Code)
	require.Equal(t, http.StatusBadRequest, request(http.MethodPost, service.RoleAdmin, "1", `{}`, false).Code)
	require.Equal(t, http.StatusNotFound, request(http.MethodPost, service.RoleAdmin, "1", "", false).Code)
	const valid = `{"revision":1,"paused":false,"models":[]}`
	for _, body := range []string{"", `{}`, valid + "{}", `{"revision":1,"paused":true,"paused":false,"models":[]}`, `{"revision":1,"models":[]}`, `{"revision":1,"paused":false,"models":null}`,
		`{"revision":1,"paused":false,"models":[],"api_key":"invalid"}`,
		`{"revision":1,"paused":false,"models":[{"params":{"unsupported":"invalid"}}]}`} {
		w = request(http.MethodPut, service.RoleAdmin, "1", body, false)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.NotContains(t, w.Body.String(), "api_key")
	}
	w = request(http.MethodPut, service.RoleAdmin, "1", valid, false)
	require.Equal(t, http.StatusNotFound, w.Code)
}
