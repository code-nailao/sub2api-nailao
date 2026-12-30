package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelHubEndpointIsolation(t *testing.T) {
	groupID := int64(77)
	t.Cleanup(service.SetHubBindings([]service.HubBinding{{GroupID: groupID, AccountIDs: []int64{5}}}))
	k := &service.APIKey{GroupID: &groupID, Group: &service.Group{ID: groupID, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"family/name"}}}}
	r := gin.New()
	auth := func(c *gin.Context) {
		if !admitHubGateway(c, k) {
			return
		}
		c.Set(string(ContextKeyAPIKey), k)
		c.Next()
	}
	success := func(c *gin.Context) { c.Status(204) }
	r.GET("/v1/models/:model/:hub_model", MarkHubGateway, auth, GroupModelAllowlist(), success)
	r.GET("/models", auth, success)
	for url, code := range map[string]int{"/v1/models/family/name": 204, "/v1/models/family/denied": 404, "/models": 403} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, code, w.Code, url)
	}
}
