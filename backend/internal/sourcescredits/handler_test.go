package sourcescredits

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const creditsURL = "/api/v1/admin/invoices/credits"

func testRouter(db *sql.DB, subjectID int64, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	admin := engine.Group("/api/v1/admin", func(c *gin.Context) {
		if subjectID >= 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: subjectID})
		}
		if role != "" {
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
	})
	h := New(db)
	h.Register(engine.Group("/api/v1"), nil)
	h.Register(nil, admin)
	return engine
}

func request(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	return resp
}

func payload(user, adjustment int, source string, paid, principal int, ref string) string {
	return fmt.Sprintf(`{"user_id":%d,"adjustment_id":%d,"source":%q,"paid_cents":%d,"principal_cents":%d,"reference":%q}`,
		user, adjustment, source, paid, principal, ref)
}

func TestAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		id     int64
		role   string
		status int
	}{
		{-1, domain.RoleAdmin, http.StatusUnauthorized},
		{0, domain.RoleAdmin, http.StatusUnauthorized},
		{1, "", http.StatusForbidden},
		{1, domain.RoleUser, http.StatusForbidden},
	} {
		router := testRouter(nil, tc.id, tc.role)
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			require.Equal(t, http.StatusNotFound, request(router, method, "/api/v1/invoices/credits", "").Code)
			resp := request(router, method, creditsURL+"?user_id=1", `{"admin_id":1}`)
			require.Equal(t, tc.status, resp.Code)
			require.Equal(t, "no-store", resp.Header().Get("Cache-Control"))
		}
	}
}

func TestRejectInvalidRequestBeforeDatabase(t *testing.T) {
	router := testRouter(nil, 1, domain.RoleAdmin)
	for _, query := range []string{"", "user_id=-1", "user_id=1&user_id=1", "user_id=0", "user_id=1.2", "user_id=invalid"} {
		resp := request(router, http.MethodGet, creditsURL+"?"+query, "")
		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.NotContains(t, resp.Body.String(), "invalid")
	}
	const ref = "PRIVATE"
	valid := payload(1, 1, "gift", 0, 0, ref)
	for _, body := range []string{
		`{}`, valid + `{}`, valid + strings.Repeat(" ", 4096),
		strings.Replace(valid, `"paid_cents":0,`, "", 1),
		strings.Replace(valid, `"principal_cents":0`, `"principal_cents":null`, 1),
		strings.Replace(valid, `"paid_cents":0`, `"paid_cents":0.5`, 1),
		`{"admin_id":1,` + valid[1:], `{"bonus_cents":1,` + valid[1:], `{"USER_ID":2,` + valid[1:],
		payload(0, 1, "gift", 0, 0, ref), payload(1, -1, "gift", 0, 0, ref),
		payload(1, 1, "gift", 1, 0, ref), payload(1, 1, "gift", 0, 1, ref),
		payload(1, 1, "other", 1, 1, ref), payload(1, 1, "u", 0, 1, ref),
		payload(1, 1, "transfer", 1, -1, ref), payload(1, 1, "u", 1, 0, ref),
		strings.Replace(payload(1, 1, "transfer", 1, 1, ref), `"paid_cents":1`, `"paid_cents":9223372036854775807`, 1),
	} {
		resp := request(router, http.MethodPost, creditsURL, body)
		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.NotContains(t, resp.Body.String(), ref)
	}
	for _, bad := range []string{"", " ", "a@b", "-ab", "a b", "a/b", "用户信息", strings.Repeat("X", 41),
		strings.Repeat("0", 11), "000-0000-0000", "T" + strings.Repeat("A", 33)} {
		resp := request(router, http.MethodPost, creditsURL, payload(1, 1, "gift", 0, 0, bad))
		require.Equal(t, http.StatusBadRequest, resp.Code)
		if len(bad) > 1 {
			require.NotContains(t, resp.Body.String(), bad)
		}
	}
}

func TestBonusRoundsHalfUpFromPrincipal(t *testing.T) {
	for _, tc := range []struct{ principal, bonus int64 }{{1, 0}, {49, 0}, {50, 1}, {149, 1}, {150, 2}, {999, 10}} {
		r := registration{Source: "transfer", PrincipalCents: &tc.principal}
		bonus, err := r.bonus(tc.principal + tc.bonus)
		require.NoError(t, err)
		require.Equal(t, tc.bonus, bonus)
		_, err = r.bonus(tc.principal + tc.bonus + 1)
		require.ErrorIs(t, err, errMismatch)
	}
}
