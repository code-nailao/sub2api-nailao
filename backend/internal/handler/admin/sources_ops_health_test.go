package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/gin-gonic/gin"
)

func TestSourcesHealthRoutesRequireStepUpForEveryWrite(t *testing.T) {
	r := gin.New()
	h := &AccountHandler{}
	group := r.Group("/api/v1/admin/credential-guard")
	h.RegisterSourcesHealth(group, func(c *gin.Context) {
		c.AbortWithStatus(http.StatusPreconditionRequired)
	})
	for _, route := range []struct{ method, suffix string }{
		{http.MethodPut, "/policies"},
		{http.MethodPost, "/accounts/1/check"},
		{http.MethodPost, "/accounts/1/restore"},
	} {
		recorder := httptest.NewRecorder()
		r.ServeHTTP(recorder, httptest.NewRequest(route.method, "/api/v1/admin/credential-guard"+route.suffix, nil))
		if recorder.Code != http.StatusPreconditionRequired {
			t.Fatalf("%s %s bypassed step-up, HTTP %d", route.method, route.suffix, recorder.Code)
		}
	}
	for _, suffix := range []string{"", "/groups", "/events"} {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/credential-guard"+suffix, nil)
		req = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{}))
		r.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusForbidden || recorder.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("scoped administrator read %s returned HTTP %d", suffix, recorder.Code)
		}
	}
}

func TestSourcesHealthPolicyRejectsUnrecognizedFieldsAndOversizedBodies(t *testing.T) {
	for _, body := range []string{
		`{"scope":"account","unrecognized":"synthetic-fixture"}`,
		`{} {}`,
		`{"scope":"` + strings.Repeat("x", 17<<10) + `"}`,
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		if _, ok := decodeHealthPolicy(c); ok || recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid payload returned HTTP %d", recorder.Code)
		}
		if strings.Contains(recorder.Body.String(), "synthetic-fixture") {
			t.Fatal("invalid request was reflected")
		}
	}
}

func TestSourcesHealthFilterParsesIDsAndRejectsOverflow(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/?group_id=2&page=3&page_size=5&state=manual", nil)
	f, ok := parseHealthFilter(c)
	if !ok || f.Page != 3 || f.PageSize != 5 || f.GroupID != 2 || f.State != "manual" {
		t.Fatalf("unexpected parsed filter: %#v", f)
	}
	recorder = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/?account_id=10000000000000000000", nil)
	if _, ok := parseHealthFilter(c); ok || recorder.Code != http.StatusBadRequest {
		t.Fatalf("overflowing account ID returned HTTP %d", recorder.Code)
	}
}
