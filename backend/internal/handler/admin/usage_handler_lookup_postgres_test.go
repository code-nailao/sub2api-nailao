//go:build integration

package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdminUsageLookupPostgres(t *testing.T) {
	db := adminDepositPostgres(t)
	ctx := t.Context()
	insert := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, query, args...).Scan(&id))
		return id
	}
	userID := insert(`INSERT INTO users (email, password_hash) VALUES ('usage-lookup@example.invalid', '') RETURNING id`)
	accountID := insert(`INSERT INTO accounts (name, platform, type) VALUES ('fixture', 'fixture', 'fixture') RETURNING id`)
	key1 := insert(`INSERT INTO api_keys (user_id, key, name) VALUES ($1, 'fixture-one', 'fixture') RETURNING id`, userID)
	key2 := insert(`INSERT INTO api_keys (user_id, key, name) VALUES ($1, 'fixture-two', 'fixture') RETURNING id`, userID)
	insertLog := func(keyID int64, requestID string, upstreamID any, requestedModel string, at time.Time) int64 {
		t.Helper()
		return insert(`INSERT INTO usage_logs
			(user_id, api_key_id, account_id, request_id, upstream_request_id, model, requested_model, created_at)
			VALUES ($1, $2, $3, $4, $5, 'fixture-wire-model', $6, $7) RETURNING id`,
			userID, keyID, accountID, requestID, upstreamID, requestedModel, at)
	}
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	overlap := insertLog(key1, "fixture-id", "fixture-id", "c-requested", start)
	client1 := insertLog(key1, "client:fixture-id", nil, "a-requested", start)
	client2 := insertLog(key2, "client:fixture-id", nil, "b-requested", start)
	local := insertLog(key1, "local:fixture-id", nil, "a-requested", start.AddDate(0, 0, 1))
	upstreamOnly := insertLog(key1, "fixture@invalid", "fixture-id", "z-requested", start.AddDate(0, 0, -1))
	qualifiedUpstream := insertLog(key1, "fixture-other", "client:fixture-id", "a-requested", start.AddDate(0, 0, -2))
	hiddenUpstream := insertLog(key1, "fixture-hidden", "secret-fixture-rejected", "a-requested", start)
	insertLog(key1, "fixture-id-suffix", "prefix-fixture-id", "a-requested", start)
	insertLog(key1, "Fixture-id", "FIXTURE-ID", "a-requested", start)
	longUpstream := strings.Repeat("u", 128)
	longUpstreamRow := insertLog(key1, "fixture-long", longUpstream, "a-requested", start)

	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	usageService := service.NewUsageService(repository.NewUsageLogRepository(client, db), nil, nil, nil)
	diagnostics := sourcesdiagnostics.New(db)
	defer diagnostics.Stop()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	var resolutions []string
	router.GET("/api/v1/admin/usage", NewUsageHandler(usageService, nil, nil, nil).ListWithDiagnostics(func(ctx context.Context, f usagestats.UsageLogFilters) (usagestats.RequestAliases, error) {
		term := f.RequestLookup
		resolutions = append(resolutions, term)
		if term == "gateway-match" {
			return usagestats.RequestAliases{client1: "gateway"}, nil
		}
		if term == "gateway-unavailable" || term == "msg_unavailable" {
			return nil, context.DeadlineExceeded
		}
		return diagnostics.ResolveUsageLogID(ctx, f)
	}))

	type page struct {
		Incomplete bool   `json:"request_match_incomplete"`
		Revision   string `json:"request_match_revision"`
		Coverage   string `json:"request_match_coverage"`
		Items      []struct {
			ID                int64   `json:"id"`
			RequestID         string  `json:"request_id"`
			RequestMatch      string  `json:"request_match"`
			UpstreamRequestID *string `json:"upstream_request_id"`
		} `json:"items"`
		Total int64 `json:"total"`
		Pages int   `json:"pages"`
	}
	list := func(query string, want ...int64) page {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage?"+query, nil))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "fixture-one")
		require.NotContains(t, rec.Body.String(), "fixture-two")
		require.NotContains(t, rec.Body.String(), "message_id_digest")
		require.NotContains(t, rec.Body.String(), "m1$")
		var envelope struct{ Data page }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		got := envelope.Data
		require.NotNil(t, got.Items)
		require.Len(t, got.Items, len(want))
		for i, id := range want {
			require.Equal(t, id, got.Items[i].ID)
		}
		return got
	}

	lookup := fmt.Sprintf("request_lookup=fixture-id&page_size=2&exact_total=true&account_id=%d", accountID)
	first := list(lookup+"&page=1", local, client2)
	require.Equal(t, "gateway", first.Items[0].RequestMatch)
	require.Equal(t, "client", first.Items[1].RequestMatch)
	require.Equal(t, int64(3), first.Total)
	require.Equal(t, 2, first.Pages)
	second := list(lookup+"&page=2", client1, overlap)
	require.Len(t, first.Revision, 64)
	require.Equal(t, first.Revision, second.Revision)
	require.Equal(t, "billing", second.Items[1].RequestMatch)
	require.Equal(t, int64(5), second.Total)
	third := list(lookup+"&page=3", upstreamOnly)
	require.Equal(t, "upstream", third.Items[0].RequestMatch)
	require.Equal(t, int64(5), third.Total)
	require.Equal(t, 3, third.Pages)
	require.Empty(t, third.Items[0].RequestID)
	require.Equal(t, new("fixture-id"), third.Items[0].UpstreamRequestID)
	list(lookup + "&page=4")
	require.Equal(t, []string{"fixture-id", "fixture-id", "fixture-id", "fixture-id"}, resolutions)

	list("request_lookup=fixture-id&sort_by=model&sort_order=asc", client1, local, client2, overlap, upstreamOnly)
	list("request_lookup=fixture-id&model=a-requested&start_date=2025-01-02&end_date=2025-01-02&timezone=UTC", client1)
	list(fmt.Sprintf("request_lookup=fixture-id&api_key_id=%d", key2), client2)
	list("request_lookup=client%3Afixture-id", client2, client1, qualifiedUpstream)
	list("request_lookup=local%3Afixture-id", local)
	list("request_lookup="+longUpstream, longUpstreamRow)
	require.Zero(t, list("request_lookup=fixture-missing").Total)
	list("request_id=fixture-id", overlap)

	rowLookup := fmt.Sprintf("usage_log_id=%d", client1)
	require.Equal(t, int64(1), list(rowLookup, client1).Total)
	require.Equal(t, int64(1), list(rowLookup+"&page=2").Total)
	list(rowLookup+"&request_lookup=fixture-id", client1)
	require.Zero(t, list(rowLookup+"&request_lookup=local%3Afixture-id").Total)
	require.Zero(t, list(rowLookup+"&request_id=fixture-id").Total)
	require.Zero(t, list(rowLookup+"&start_date=2025-01-03&timezone=UTC").Total)

	byID := list(fmt.Sprintf("usage_log_id=%d", hiddenUpstream), hiddenUpstream)
	require.Equal(t, "fixture-hidden", byID.Items[0].RequestID)
	require.Nil(t, byID.Items[0].UpstreamRequestID)
	require.Equal(t, "row", byID.Items[0].RequestMatch)
	require.Contains(t, resolutions, "fixture-missing")
	resolutions = nil
	require.Equal(t, "gateway", list("request_lookup=gateway-match", client1).Items[0].RequestMatch)
	list(fmt.Sprintf("request_lookup=gateway-match&api_key_id=%d", key2))
	list("request_lookup=gateway-match&start_date=2025-01-03&timezone=UTC")
	list("request_lookup=gateway-match&page=2")
	list("request_lookup=gateway-match&"+rowLookup, client1)
	require.Len(t, resolutions, 5)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage?request_lookup=gateway-unavailable", nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.NotContains(t, rec.Body.String(), context.DeadlineExceeded.Error())
	degraded := insertLog(key1, "client:gateway-unavailable", nil, "fixture-model", start)
	fallback := list("request_lookup=gateway-unavailable", degraded)
	require.True(t, fallback.Incomplete)
	require.Empty(t, fallback.Revision)
	require.Equal(t, "client", fallback.Items[0].RequestMatch)

	t.Run("message coverage and coexisting direct identifiers", func(t *testing.T) {
		before := len(resolutions)
		found := insertLog(key1, "local:verified", nil, "a", start)
		sibling := insertLog(key2, "local:verified", nil, "b", start)
		billing := insertLog(key2, "msg_shared", nil, "c", start)
		upstream := insertLog(key1, "independent", "msg_shared", "d", start)
		_, err := db.ExecContext(ctx, "UPDATE usage_logs SET message_id_digest=$1 WHERE id IN ($2,$3)", timing.MessageIDDigest("msg_shared"), found, sibling)
		require.NoError(t, err)
		raw := list("request_lookup=msg_shared", upstream, billing, sibling, found)
		require.Equal(t, "usage", raw.Coverage)
		require.False(t, raw.Incomplete)
		require.Len(t, raw.Revision, 64)
		for i, kind := range []string{"upstream", "billing", "message", "message"} {
			require.Equal(t, kind, raw.Items[i].RequestMatch)
		}
		paged := list("request_lookup=msg_shared&page_size=1&page=4", found)
		require.Equal(t, raw.Revision, paged.Revision)
		require.Equal(t, "message", paged.Items[0].RequestMatch)
		require.Empty(t, list("request_id=msg_shared", billing).Coverage)
		require.Len(t, resolutions, before)
		reduced := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"usage.read"}}})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(reduced, http.MethodGet, "/api/v1/admin/usage?request_lookup=msg_shared", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.NotContains(t, rec.Body.String(), "request_match")
		require.NotContains(t, rec.Body.String(), "upstream_request_id")
		var env struct{ Data page }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.Len(t, env.Data.Items, 1)
		require.Equal(t, billing, env.Data.Items[0].ID)
		require.Len(t, resolutions, before)
		plain := insertLog(key1, "client:msg_only-billing", nil, "e", start)
		historical := list("request_lookup=msg_only-billing", plain)
		require.Equal(t, "client", historical.Items[0].RequestMatch)
		require.Equal(t, "usage_and_recent_diagnostics", historical.Coverage)
		require.Len(t, resolutions, before+1)
		failed := insertLog(key1, "local:msg_unavailable", nil, "f", start)
		limited := list("request_lookup=msg_unavailable", failed)
		require.True(t, limited.Incomplete)
		require.Equal(t, "usage", limited.Coverage)
		require.Empty(t, limited.Revision)
	})

	t.Run("direct and verified aliases share one sorted page sequence", func(t *testing.T) {
		at := time.Now().UTC().Add(-time.Minute)
		direct := insertLog(key1, "mixed-lookup", nil, "fixture-a", at)
		alias1 := insertLog(key1, "client:scope-one", nil, "fixture-b", at)
		alias2 := insertLog(key2, "client:scope-two", "mixed-lookup", "fixture-c", at)
		_, err := db.ExecContext(ctx, `INSERT INTO ops_error_logs
 (user_id,api_key_id,account_id,request_id,client_request_id,error_phase,error_type,upstream_errors)
 VALUES ($1,$2,$4,'mixed-lookup','scope-one','upstream','upstream_error','[{"upstream_request_id":"prior-call","message":"private-error-text"}]'),
        ($1,$3,$4,'mixed-lookup','scope-two','upstream','upstream_error','[{"upstream_request_id":"prior-call"}]')`, userID, key1, key2, accountID)
		require.NoError(t, err)
		const query = "request_lookup=mixed-lookup&page_size=1&sort_by=model&sort_order=asc"
		require.Equal(t, "billing", list(query, direct).Items[0].RequestMatch)
		require.Equal(t, "gateway", list(query+"&page=2", alias1).Items[0].RequestMatch)
		last := list(query+"&page=3", alias2)
		require.Equal(t, "upstream", last.Items[0].RequestMatch)
		require.EqualValues(t, 3, last.Total)
		list(query + "&page=4")
		list("request_lookup=mixed-lookup&model=fixture-b", alias1)
		list(fmt.Sprintf("request_lookup=mixed-lookup&api_key_id=%d", key2), alias2)
		prior := list("request_lookup=prior-call", alias2, alias1)
		require.Equal(t, "attempt", prior.Items[0].RequestMatch)
		require.Equal(t, "attempt", prior.Items[1].RequestMatch)

		before := len(resolutions)
		restricted := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"usage.read"}}})
		for _, tt := range []struct {
			term string
			want int
		}{{"mixed-lookup", 1}, {"prior-call", 0}} {
			req := httptest.NewRequestWithContext(restricted, http.MethodGet, "/api/v1/admin/usage?request_lookup="+tt.term, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code)
			var env struct{ Data page }
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
			require.Len(t, env.Data.Items, tt.want)
			if tt.want > 0 {
				require.Equal(t, direct, env.Data.Items[0].ID)
			}
			for _, value := range []string{"request_match", "upstream_request_id", "private-error-text", "fixture-one", "fixture-two", "scope-one", "scope-two"} {
				require.NotContains(t, rec.Body.String(), value)
			}
		}
		require.Len(t, resolutions, before, "restricted usage permission must not probe diagnostics")
	})

	t.Run("lookahead never decodes another page as a visible result", func(t *testing.T) {
		old := insertLog(key1, "client:page-check", nil, "fixture", start)
		first := insertLog(key2, "client:page-check", nil, "fixture", start.Add(time.Minute))
		_, err := db.ExecContext(ctx, "UPDATE usage_logs SET billing_snapshot='[]'::jsonb WHERE id=$1", old)
		require.NoError(t, err)
		for _, f := range []usagestats.UsageLogFilters{
			{UserID: userID, PersonalRequestID: "page-check"},
			{RequestLookup: "page-check"},
		} {
			f.RequestMatch = &usagestats.RequestMatchState{}
			rows, _, err := usageService.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 1, SortBy: "created_at", SortOrder: "desc"}, f)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.Equal(t, first, rows[0].ID)
			require.NotEmpty(t, f.RequestMatch.Revision)
			_, _, err = usageService.ListWithFilters(ctx, pagination.PaginationParams{Page: 2, PageSize: 1, SortBy: "created_at", SortOrder: "desc"}, f)
			require.ErrorContains(t, err, "decode billing snapshot")
		}
	})
	t.Run("a full probe does not decode the damaged lookahead row", func(t *testing.T) {
		const term = "full-page-check"
		old := insertLog(key1, "earliest-check", term, "fixture", start)
		_, err := db.ExecContext(ctx, "UPDATE usage_logs SET billing_snapshot='[]'::jsonb WHERE id=$1", old)
		require.NoError(t, err)
		var newest int64
		for i := 1; i <= 8; i++ {
			newest = insertLog(key2, fmt.Sprintf("visible-check-%d", i), term, "fixture", start.Add(time.Duration(i)*time.Minute))
		}
		f := usagestats.UsageLogFilters{RequestLookup: term, RequestMatch: &usagestats.RequestMatchState{}}
		p := pagination.PaginationParams{Page: 1, PageSize: 8, SortBy: "created_at", SortOrder: "desc"}
		rows, page, err := usageService.ListWithFilters(ctx, p, f)
		require.NoError(t, err)
		require.Len(t, rows, p.PageSize)
		require.Equal(t, newest, rows[0].ID)
		require.True(t, page.TotalIsLowerBound)
		require.NotEmpty(t, f.RequestMatch.Revision)
		p.Page++
		_, _, err = usageService.ListWithFilters(ctx, p, f)
		require.ErrorContains(t, err, "decode billing snapshot")
	})
	t.Run("literal prefix, mixed filters, isolation and overflow", func(t *testing.T) {
		previousResolutions := len(resolutions)
		raw := insertLog(key1, "msg_page-one", nil, "a-requested", start)
		qualified := insertLog(key2, "client:msg_page-two", nil, "b-requested", start)
		insertLog(key1, "msgXpage-three", "msg_page-upstream", "a-requested", start)
		insertLog(key1, "local:msg_page-four", nil, "a-requested", start.AddDate(0, 0, 1))
		const prefix = "request_prefix=msg_page&start_date=2025-01-02&end_date=2025-01-02&timezone=UTC"
		require.Equal(t, int64(2), list(prefix+"&page_size=1", qualified).Total)
		list(prefix+"&page_size=1&page=2", raw)
		list(prefix+"&model=b-requested", qualified)
		list(prefix+"&sort_by=model&sort_order=asc", raw, qualified)
		list(prefix + "&model=missing")
		require.Len(t, resolutions, previousResolutions)
		other := insert("INSERT INTO users (email, password_hash) VALUES ('other@example.invalid', '') RETURNING id")
		otherKey := insert("INSERT INTO api_keys (user_id, key, name) VALUES ($1, 'fixture-other', 'fixture') RETURNING id", other)
		foreign := insert("INSERT INTO usage_logs (user_id, api_key_id, account_id, request_id, model, created_at) VALUES ($1,$2,$3,'client:msg_page-two','fixture',$4) RETURNING id", other, otherKey, accountID, start)
		end := start.AddDate(0, 0, 1)
		for _, filter := range []usagestats.UsageLogFilters{
			{UserID: userID, PersonalRequestID: "msg_page-two"},
			// A malformed candidate list still cannot override the owner or key.
			{UserID: userID, PersonalRequestID: "gateway-alias", RequestAliases: usagestats.RequestAliases{foreign: "gateway", qualified: "gateway"}},
			{UserID: userID, APIKeyID: key2, PersonalRequestID: "gateway-alias", RequestAliases: usagestats.RequestAliases{foreign: "gateway", raw: "gateway", qualified: "gateway"}},
			{UserID: userID, RequestPrefix: "msg_page-two", StartTime: &start, EndTime: &end},
			{UserID: userID, PersonalRequestID: "msg_page-upstream"},
		} {
			rows, result, err := usageService.ListWithFilters(ctx, pagination.DefaultPagination(), filter)
			require.NoError(t, err)
			if filter.PersonalRequestID == "msg_page-upstream" {
				require.Empty(t, rows)
				require.Zero(t, result.Total)
				continue
			}
			require.Len(t, rows, 1)
			require.Equal(t, qualified, rows[0].ID)
			require.Equal(t, int64(1), result.Total)
		}
		_, err := db.ExecContext(ctx, "INSERT INTO usage_logs (user_id, api_key_id, account_id, request_id, model, created_at) SELECT $1,$2,$3,'msg_page-'||i,'fixture',$4 FROM generate_series(1,1001) i", userID, key1, accountID, start)
		require.NoError(t, err)
		for _, query := range []string{prefix, prefix + "&request_lookup=msg_page", prefix + "&usage_log_id=1", "request_prefix=msg_page"} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage?"+query, nil))
			require.Equal(t, http.StatusBadRequest, rec.Code)
			if query == prefix {
				require.Contains(t, rec.Body.String(), "USAGE_REQUEST_TOO_BROAD")
			}
		}
	})
}
