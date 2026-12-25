package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccountQualityVisibilityHTTP(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h := &AccountHandler{accountTestService: service.ProvideAccountTestService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, db, nil, nil, nil, nil, nil, nil,
	)}
	const path = "/api/v1/admin/accounts/quality-visibility"
	request := func(method, body string, full bool, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		p := &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: full,
			Rules: []adminaccess.Rule{{AllGroups: true, Permissions: []string{"accounts.read", "accounts.update"}}}}}
		require.Equal(t, full, adminaccess.RouteAllowed(p.Policy, method, path))
		c.Request = req.WithContext(adminaccess.WithPrincipal(req.Context(), p))
		h.QualityVisibility(c)
		require.Equal(t, want, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w.Body.String()
	}
	const empty = `{"revision":0,"probe_excluded_group_ids":[],"metrics_excluded_group_ids":[]}`
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		request(method, empty, false, http.StatusForbidden)
	}
	for _, body := range []string{
		`{"probe_excluded_group_ids":[],"metrics_excluded_group_ids":[]}`,
		`{"revision":0,"probe_excluded_group_ids":[]}`,
		`{"revision":0,"probe_excluded_group_ids":null,"metrics_excluded_group_ids":[]}`,
		`{"revision":-1,"probe_excluded_group_ids":[],"metrics_excluded_group_ids":[]}`,
		`{"revision":0,"probe_excluded_group_ids":[2,2],"metrics_excluded_group_ids":[]}`,
		`{"revision":0,"probe_excluded_group_ids":[],"metrics_excluded_group_ids":[0]}`,
		`{"revision":0,"probe_excluded_group_ids":[],"metrics_excluded_group_ids":[],"enabled":true}`,
		empty + "{}",
	} {
		request(http.MethodPut, body, true, http.StatusBadRequest)
	}
	read := func(revision int) {
		mock.ExpectQuery("SELECT revision, probe_excluded_group_ids, metrics_excluded_group_ids").
			WillReturnRows(sqlmock.NewRows([]string{"revision", "probes", "metrics"}).AddRow(revision, "{}", "{}"))
	}
	read(0)
	require.JSONEq(t, `{"code":0,"message":"success","data":`+empty+`}`, request(http.MethodGet, "", true, http.StatusOK))
	mock.ExpectQuery("UPDATE sources_account_quality_visibility").WithArgs("{}", "{}", 0).
		WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(1))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"revision":1,"probe_excluded_group_ids":[],"metrics_excluded_group_ids":[]}}`,
		request(http.MethodPut, empty, true, http.StatusOK))
	mock.ExpectQuery("UPDATE sources_account_quality_visibility").WillReturnRows(sqlmock.NewRows([]string{"revision"}))
	read(1)
	request(http.MethodPut, empty, true, http.StatusConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}
