package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type referenceAdminRepo struct {
	service.SettingRepository
	value  *string
	writes int
}

func (r *referenceAdminRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	d := map[string]string{}
	if r.value != nil {
		d[service.SettingKeyModelPlazaReferencePrices] = *r.value
	}
	return d, nil
}
func (r *referenceAdminRepo) CompareAndSwapModelPlazaReferencePrices(_ context.Context, old *string, value string) (bool, error) {
	if (old == nil) != (r.value == nil) || old != nil && *old != *r.value {
		return false, nil
	}
	r.value = &value
	r.writes++
	return true, nil
}

func TestModelPlazaReferenceAdminRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &referenceAdminRepo{}
	h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
	r := gin.New()
	r.GET("/reference", h.GetModelPlazaReferencePrices)
	r.PUT("/reference", h.UpdateModelPlazaReferencePrices)
	serve := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/reference", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}
	w := serve(http.MethodGet, "")
	require.Equal(t, 200, w.Code)
	var got struct {
		Data service.ModelPlazaReferencePrices `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.NotEmpty(t, got.Data.Revision)
	for _, bad := range []string{`{}`, `{"entries":null}`, `{"entries":[],"extra":true}`, `{"entries":[]}`} {
		w = serve(http.MethodPut, bad)
		require.Equal(t, 400, w.Code)
		require.Zero(t, repo.writes)
	}
	body := `{"entries":[{"platform":"kimi","model":"model-a","currency":"CNY","input_price":0}],"revision":"` + got.Data.Revision + `"}`
	w = serve(http.MethodPut, body)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, 1, repo.writes)
	w = serve(http.MethodPut, body)
	require.Equal(t, 409, w.Code)
	require.Equal(t, 1, repo.writes)
}

func TestModelPlazaReferenceAdminRestrictedKeyRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &referenceAdminRepo{}
	h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/reference", nil)
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"groups.read"}}}))
		if method == http.MethodGet {
			h.GetModelPlazaReferencePrices(c)
		} else {
			h.UpdateModelPlazaReferencePrices(c)
		}
		require.Equal(t, 403, w.Code)
		require.Zero(t, repo.writes)
	}
	require.False(t, adminaccess.RouteAllowed(adminaccess.Policy{GlobalPermissions: []string{"groups.read"}}, "PUT", "/api/v1/admin/settings/model-plaza-reference-prices"))
	require.True(t, adminaccess.RouteAllowed(adminaccess.Policy{FullAccess: true}, "PUT", "/api/v1/admin/settings/model-plaza-reference-prices"))
}
