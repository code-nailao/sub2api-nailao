package sourcesinvoices

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func routes(h *Handler, uid int64, role string) http.Handler {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if uid != 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: uid})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
	})
	h.Register(r.Group(""), nil)
	h.Register(nil, r.Group("/admin"))
	return r
}

func request(r http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	return res
}

func TestInvoiceOrderSelectionNeedsOnlyPageAndPolicy(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	user := routes(New(db), 1, domain.RoleUser)
	for _, readFailure := range []bool{false, true} {
		mock.ExpectQuery("SELECT value FROM settings WHERE key = $1").WithArgs("invoice_mode").
			WillReturnRows(sqlmock.NewRows([]string{"value"}))
		mock.ExpectQuery(eligibleOrderPage).WithArgs(1, receiptNetworks, true, "", 20, 0).
			WillReturnRows(sqlmock.NewRows([]string{"page"}).AddRow([]byte(`{"items":[],"total":0}`)))
		policy := mock.ExpectQuery(selectInvoicePolicy).WithArgs(invoicePolicyKey)
		if readFailure {
			policy.WillReturnError(errors.New("policy unavailable"))
		} else {
			policy.WillReturnRows(sqlmock.NewRows([]string{"value"}))
		}
		res := request(user, "GET", "/invoices/orders?eligible=true", nil)
		require.Equal(t, http.StatusOK, res.Code)
		require.JSONEq(t, `{"code":0,"message":"success","data":{"items":[],"total":0,"minimum_amount_cents":10000}}`, res.Body.String())
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestSubjectRequired(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, uid := range []int64{0, -1} {
		r := routes(New(nil), uid, domain.RoleAdmin)
		for _, route := range []string{"GET /invoices/headers", "POST /invoices/headers", "PUT /invoices/headers/1",
			"DELETE /invoices/headers/1", "GET /invoices/orders", "POST /invoices/preview", "POST /invoices", "GET /invoices",
			"GET /admin/invoices", "GET /admin/invoices/orders", "GET /admin/invoices/policy", "PUT /admin/invoices/policy",
			"GET /invoices/1/pictures/1", "GET /admin/invoices/1/pictures/1",
			"POST /admin/invoices/1/finance", "POST /admin/invoices/1/reopen", "PATCH /admin/invoices/1"} {
			method, path, _ := strings.Cut(route, " ")
			require.Equal(t, http.StatusUnauthorized, request(r, method, path, nil).Code)
		}
	}
	r := routes(New(nil), 1, domain.RoleUser)
	require.Equal(t, http.StatusForbidden, request(r, "POST", "/admin/invoices/1/finance", gin.H{"confirmed": true}).Code)
	require.Equal(t, http.StatusNotFound, request(r, "POST", "/invoices/1/finance", gin.H{"confirmed": true}).Code)
	require.Equal(t, http.StatusForbidden, request(r, "POST", "/admin/invoices/1/reopen", nil).Code)
	require.Equal(t, http.StatusNotFound, request(r, "POST", "/invoices/1/reopen", nil).Code)
	require.Equal(t, http.StatusForbidden, request(r, "PATCH", "/admin/invoices/1", nil).Code)
	require.Equal(t, http.StatusForbidden, request(r, "GET", "/admin/invoices", nil).Code)
	require.Equal(t, http.StatusForbidden, request(r, "GET", "/admin/invoices/policy", nil).Code)
	require.Equal(t, http.StatusForbidden, request(r, "GET", "/admin/invoices/orders", nil).Code)
	require.Equal(t, http.StatusForbidden, request(r, "PUT", "/admin/invoices/policy", nil).Code)
}

func TestInvoiceReopenValidation(t *testing.T) {
	admin := routes(New(nil), 1, domain.RoleAdmin)
	const path = "/admin/invoices/1/reopen"
	for _, body := range []gin.H{
		{"revision": "1"}, {"reason": "  ", "revision": "1"},
		{"reason": strings.Repeat("例", 161), "revision": "1"},
		{"reason": "private-input\x00", "revision": "1"},
		{"reason": "private-input"}, {"reason": "private-input", "revision": ""},
		{"reason": "private-input", "revision": 1},
		{"reason": "private-input", "revision": "1", "picture_revision": 1},
		{"reason": "private-input", "revision": "1", "picture_revision": "1\x00"},
		{"reason": "private-input", "revision": "1", "created_by": 1},
	} {
		res := request(admin, "POST", path, body)
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.NotContains(t, res.Body.String(), "private-input")
	}
	for _, raw := range []string{"null", "false", `"1"`, "1.5", "-1", "9223372036854775808", "0,\"REWORK_ID\":1"} {
		for _, tc := range []struct{ method, path, prefix string }{
			{"POST", path, `{"reason":"private-input","revision":"1",`},
			{"POST", "/admin/invoices/1/finance", `{"confirmed":true,`},
			{"PATCH", "/admin/invoices/1", `{"status":"issued","number":"private-input",`},
		} {
			res := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.prefix+`"rework_id":`+raw+"}"))
			admin.ServeHTTP(res, req)
			require.Equal(t, http.StatusBadRequest, res.Code)
			require.NotContains(t, res.Body.String(), "private-input")
		}
	}
}

func TestInvoiceHandoffRequiresExplicitConfirmation(t *testing.T) {
	admin := routes(New(nil), 1, domain.RoleAdmin)
	const path = "/admin/invoices/1/finance"
	for _, body := range []string{
		"", "null", "{}", `{"confirmed":false}`, `{"confirmed":null}`, `{"confirmed":"true"}`,
		`{"confirmed":true,"CONFIRMED":false}`, `{"confirmed":true}{}`,
		`{"confirmed":true,"finance_sent_by":1}`, `{"confirmed":true,"note":"private-input"}`,
	} {
		res := httptest.NewRecorder()
		admin.ServeHTTP(res, httptest.NewRequest("POST", path, strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.NotContains(t, res.Body.String(), "private-input")
	}
	for _, id := range []string{"0", "-1", "invalid"} {
		res := request(admin, "POST", "/admin/invoices/"+id+"/finance", gin.H{"confirmed": true})
		require.Equal(t, http.StatusBadRequest, res.Code)
	}
	for _, body := range []string{
		`{"status":"rejected","reason":"private-input","confirmed_not_issued":"true"}`,
		`{"status":"rejected","reason":"private-input","confirmed_not_issued":false,"CONFIRMED_NOT_ISSUED":true}`,
		`{"status":"issued","number":"private-input","confirmed_not_issued":true}`,
	} {
		res := httptest.NewRecorder()
		admin.ServeHTTP(res, httptest.NewRequest("PATCH", "/admin/invoices/1", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.NotContains(t, res.Body.String(), "private-input")
	}
}

func TestInvoiceStageFilterValidation(t *testing.T) {
	admin := routes(New(nil), 1, domain.RoleAdmin)
	for _, query := range []string{
		"stage=private-input", "stage=pending", "stage=issued", "status=processing", "status=open",
		"stage=open&status=pending", "stage=rejected&status=rejected", "stage=&stage=processing",
		"status=pending&status=issued", "stage=open&invoice_id=1&invoice_id=2",
		"stage=open&invoice_id=", "stage=delivered&invoice_id=-1", "q=one&q=two",
	} {
		res := request(admin, "GET", "/admin/invoices?"+query, nil)
		require.Equal(t, http.StatusBadRequest, res.Code, query)
		require.NotContains(t, res.Body.String(), "private-input")
	}
}

func TestValidationDoesNotEchoInput(t *testing.T) {
	r := routes(New(nil), 1, domain.RoleAdmin)
	for _, tt := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/invoices", gin.H{"user_id": "private-input"}},
		{"POST", "/invoices/headers", header{Kind: "company", Name: "private-input"}},
		{"PATCH", "/admin/invoices/1", decision{Status: "pending", Reason: "private-input"}},
		{"PATCH", "/admin/invoices/1", decision{Status: "issued"}},
		{"PATCH", "/admin/invoices/1", decision{Status: "rejected"}},
		{"GET", "/invoices?status=private-input", nil},
		{"GET", "/invoices/orders?eligible=private-input", nil},
	} {
		res := request(r, tt.method, tt.path, tt.body)
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.NotContains(t, res.Body.String(), "private-input")
	}
}

func TestAmbiguousApplicationRejected(t *testing.T) {
	r := routes(New(nil), 1, domain.RoleUser)
	for _, body := range []string{
		`{"header_id":1,"order_ids":[1],"ORDER_IDS":[2],"email":"owner@example.invalid"}`,
		`{"header_id":1,"order_ids":[1],"email":"owner@example.invalid","amount_cents":1}`,
		`{"header_id":1,"order_ids":[1],"email":"owner@example.invalid","user_id":2}`,
		`{"header_id":1,"order_ids":[1],"email":"owner@example.invalid"}{}`,
	} {
		req := httptest.NewRequest("POST", "/invoices", strings.NewReader(body))
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.NotContains(t, res.Body.String(), "owner")
	}
}

func TestBatchLimitAndSignedIDs(t *testing.T) {
	ids := make([]int64, maxOrders)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	b, err := splitOrders(append(ids, 1, 2))
	require.NoError(t, err)
	require.Len(t, b.payments, maxOrders)
	for _, bad := range [][]int64{nil, {0}, {-maxSafeInteger - 1}, append(ids, -1)} {
		_, err := splitOrders(bad)
		require.ErrorIs(t, err, errInput)
	}
	b, err = splitOrders([]int64{1, -1, 1, -1})
	require.NoError(t, err)
	require.Len(t, b.payments, 1)
	require.Len(t, b.credits, 1)
}
