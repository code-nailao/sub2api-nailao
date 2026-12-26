package admin

import (
	"encoding/json"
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

func TestAccountQualityRestrictedAdminDenied(t *testing.T) {
	h := &AccountHandler{}
	for _, handler := range []gin.HandlerFunc{
		h.QualityBatch, h.QualityMetricsBatch, h.ProbeDefaults, h.PreviewProbePlans, h.ApplyProbePlans,
		h.ProbeBanks, h.SaveProbeBank, h.DeleteProbeBank,
		h.ProbeDetails, h.SaveProbePlan, h.RunProbe, h.AcknowledgeProbe,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		c.Request = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{
			Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{AllGroups: true, Permissions: []string{"accounts.read"}}}},
		}))
		handler(c)
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}

func TestAccountQualityRunInputCannotSupplyQuestionOrAnswer(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"bank_id":2,"model":"test","confirm_cost":true}`, true},
		{`{"bank_ids":[2,3],"model":"test","confirm_cost":true}`, true},
		{`{"answer":"injected"}`, false},
		{`{"question":{"prompt":"untrusted"}}`, false},
		{`{"bank_ids":[2,3]}{}`, false},
		{`{"model":"` + strings.Repeat("x", 4096) + `"}`, false},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		var input service.ProbeRunInput
		require.Equal(t, tc.valid, qualityJSON(c, &input, 4096))
		if !tc.valid {
			require.Equal(t, http.StatusBadRequest, w.Code)
		}
	}
}

func TestAccountQualityMetricsBatchHTTP(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h := &AccountHandler{accountTestService: service.ProvideAccountTestService(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, db, nil, nil, nil, nil, nil, nil,
	)}
	post := func(body string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		h.QualityMetricsBatch(c)
		require.Equal(t, code, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w.Body.String()
	}
	for _, body := range []string{
		`{}`, `{"account_ids":[]}`, `{"account_ids":[0]}`, `{"account_ids":[-1]}`,
		`{"account_ids":[1],"window_hours":null}`, `{"account_ids":[1],"window_hours":0}`,
		`{"account_ids":[1],"window_hours":2}`, `{"account_ids":[1],"window_hours":25}`,
		`{"account_ids":[1],"window_hours":1.5}`, `{"account_ids":[1],"window_hours":"6"}`,
		`{"account_ids":["1"]}`, `{"account_ids":[1],"include_metrics":false}`,
		`{"account_ids":[1]}{}`, `{"account_ids":[1]}` + strings.Repeat(" ", 8192),
		`{"account_ids":[` + strings.Repeat("1,", 100) + `1]}`,
	} {
		post(body, http.StatusBadRequest)
	}
	mock.ExpectQuery("SELECT a.id, CASE WHEN cardinality").WithArgs("{1,2}").
		WillReturnRows(sqlmock.NewRows([]string{"id", "hidden"}).AddRow(1, false).AddRow(2, true))
	mock.ExpectBegin()
	mock.ExpectExec("SET LOCAL").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT page.id").WithArgs("{1}", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(make([]string, 12)).AddRow(1, 1, 0, 1, 0, 20, 1, 10, 1, 1, 0, false))
	mock.ExpectCommit()
	body := post(`{"account_ids":[1,2]}`, http.StatusOK)
	var reply struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			WindowHours int                       `json:"window_hours"`
			Rows        map[string]map[string]any `json:"rows"`
			AsOf        string                    `json:"as_of"`
			Unavailable bool                      `json:"metrics_unavailable"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &reply))
	require.Zero(t, reply.Code)
	require.Equal(t, 24, reply.Data.WindowHours)
	require.Equal(t, "success", reply.Message)
	require.False(t, reply.Data.Unavailable)
	require.NotEmpty(t, reply.Data.AsOf)
	require.Len(t, reply.Data.Rows, 2)
	require.Equal(t, map[string]any{"metrics_hidden": true, "metrics": nil}, reply.Data.Rows["2"])
	row := reply.Data.Rows["1"]
	require.Len(t, row, 2)
	require.Equal(t, "ok", row["metrics_status"])
	metrics, ok := row["metrics"].(map[string]any)
	require.True(t, ok, "visible metrics must be a JSON object")
	require.Equal(t, reply.Data.AsOf, metrics["as_of"])
	require.Equal(t, 20.0, metrics["avg_tps"])
	mock.ExpectQuery("SELECT a.id, CASE WHEN cardinality").WithArgs("{1}").
		WillReturnRows(sqlmock.NewRows([]string{"id", "hidden"}).AddRow(1, false))
	mock.ExpectBegin()
	mock.ExpectExec("SET LOCAL").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT page.id").WithArgs("{1}", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(make([]string, 12)).AddRow(1, 1, 0, 1, 0, 40, 1, 10, 1, 1, 0, false))
	mock.ExpectCommit()
	body = post(`{"account_ids":[1],"window_hours":6}`, http.StatusOK)
	require.NoError(t, json.Unmarshal([]byte(body), &reply))
	require.Equal(t, 6, reply.Data.WindowHours)
	metrics, ok = reply.Data.Rows["1"]["metrics"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 40.0, metrics["avg_tps"])
	require.NoError(t, mock.ExpectationsWereMet())
}
