package admin

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminUsageListLookupFilters(t *testing.T) {
	maxLengthID := strings.Repeat("a", 128)
	tests := []struct {
		name     string
		query    string
		id       int64
		lookup   string
		legacyID string
	}{
		{name: "row ID", query: "usage_log_id=00042", id: 42},
		{name: "maximum row ID", query: "usage_log_id=9223372036854775807", id: math.MaxInt64},
		{name: "maximum request ID length", query: "request_lookup=" + maxLengthID, lookup: maxLengthID},
		{
			name: "both lookups and legacy filter", query: "usage_log_id=42&request_lookup=client%3AFixture_1&request_id=%20legacy%40fixture%20",
			id: 42, lookup: "client:Fixture_1", legacyID: "legacy@fixture",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &adminUsageRepoCapture{}
			router := newAdminUsageRequestTypeTestRouter(repo)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/usage?"+tt.query, nil))

			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, tt.id, repo.listFilters.UsageLogID)
			require.Equal(t, tt.lookup, repo.listFilters.RequestLookup)
			require.Equal(t, tt.legacyID, repo.listFilters.RequestID)
		})
	}
}

func TestAdminUsageListLookupRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		message string
	}{
		{"empty row ID", "usage_log_id=", "usage_log_id must be a single positive int64"},
		{"duplicate row ID", "usage_log_id=42&usage_log_id=42", "usage_log_id must be a single positive int64"},
		{"zero row ID", "usage_log_id=0", "usage_log_id must be a single positive int64"},
		{"negative row ID", "usage_log_id=-42", "usage_log_id must be a single positive int64"},
		{"signed row ID", "usage_log_id=%2B42", "usage_log_id must be a single positive int64"},
		{"hex row ID", "usage_log_id=0x42", "usage_log_id must be a single positive int64"},
		{"overflowing row ID", "usage_log_id=9223372036854775808", "usage_log_id must be a single positive int64"},
		{"empty lookup", "request_lookup&usage_log_id=42", "Invalid request_lookup"},
		{"blank lookup", "request_lookup=%20", "Invalid request_lookup"},
		{"empty namespace", "request_lookup=local%3A", "Invalid request_lookup"},
		{"duplicate lookup", "request_lookup=fixture&%72equest_lookup=", "Invalid request_lookup"},
		{"wildcard", "request_lookup=fixture%25", "Invalid request_lookup"},
		{"invalid character", "request_lookup=fixture%40invalid", "Invalid request_lookup"},
		{"credential-like", "request_lookup=client%3Ask-fixture-rejected", "Invalid request_lookup"},
		{"overlong", "request_lookup=" + strings.Repeat("a", 129), "Invalid request_lookup"},
		{"invalid escape", "request_lookup=%ZZ", "Invalid query parameters"},
		{"invalid row ID escape", "usage_log_id=%ZZ", "Invalid query parameters"},
		{"malformed duplicate", "request_lookup=fixture&request_lookup=%", "Invalid query parameters"},
		{"duplicate exact", "request_id=fixture&request_id=other", "Invalid query parameters"},
		{"missing exact", "request_id=", "Invalid query parameters"},
		{"duplicate account", "request_lookup=fixture&account_id=1&account_id=2", "Invalid query parameters"},
		{"negative user", "request_lookup=fixture&user_id=-3", "Invalid query parameters"},
		{"zero key", "request_lookup=fixture&api_key_id=0", "Invalid query parameters"},
		{"conflicting model", "request_lookup=fixture&model=a&model=b", "Invalid query parameters"},
		{"unsupported alias", "message_id=fixture", "Invalid query parameters"},
		{"unescaped separator", "request_lookup=fixture;ignored", "Invalid query parameters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &adminUsageRepoCapture{}
			router := newAdminUsageRequestTypeTestRouter(repo)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/usage?"+tt.query, nil))

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.JSONEq(t, `{"code":400,"message":"`+tt.message+`"}`, rec.Body.String())
			require.Zero(t, repo.listParams.Page, "the list must not be queried")
		})
	}
}

func TestAdminUsageStatsIgnoresListLookups(t *testing.T) {
	repo := &adminUsageRepoCapture{}
	router := newAdminUsageRequestTypeTestRouter(repo)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/usage/stats?nocache=1&usage_log_id=42&request_lookup=fixture", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, repo.statsFilters.StartTime)
	require.Zero(t, repo.statsFilters.UsageLogID)
	require.Empty(t, repo.statsFilters.RequestLookup)
}
