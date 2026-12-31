//go:build integration || dashboardpg

package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type usageListQueries struct {
	*sql.DB
	statements []string
	args       []any
}

func (q *usageListQueries) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	q.statements = append(q.statements, query)
	q.args = args
	return q.DB.QueryContext(ctx, query, args...)
}

func (q *usageListQueries) checkPageIDs(t *testing.T) {
	t.Helper()
	require.Len(t, q.args, 4)
	for i, arg := range q.args {
		v, ok := arg.(driver.Valuer)
		require.True(t, ok)
		value, err := v.Value()
		require.NoError(t, err)
		require.Equal(t, []string{"{1}", "{101}", "{1}", "{1}"}[i], value, "must not load labels for the lookahead row")
	}
}

// The page association query should have indexed paths on selective inputs,
// without a second visit to the usage table or a join over its history.
func (q *usageListQueries) checkLabelPlan(t *testing.T, query string, tables ...string) {
	t.Helper()
	var plan string
	require.NoError(t, q.DB.QueryRowContext(t.Context(), "EXPLAIN (ANALYZE, FORMAT JSON) "+query, q.args...).Scan(&plan))
	require.NotContains(t, plan, "usage_logs")
	require.NotContains(t, plan, "Seq Scan")
	require.GreaterOrEqual(t, strings.Count(plan, `"Index Cond"`), len(tables))
	for _, table := range tables {
		require.Contains(t, plan, `"Relation Name": "`+table+`"`)
	}
}

// Only a fresh socket-only cluster. Column grants independently check the
// projections, including the legacy account query made through the ORM.
func TestSourcesUsageListSummaryPostgres(t *testing.T) {
	ctx := t.Context()
	db := sourcesTemporaryPostgres(t)
	require.NoError(t, ApplyMigrations(ctx, db))
	db.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	exec(`
  INSERT INTO users(id,email,username,password_hash) VALUES
   (1,'owner','first','hidden-hash'), (2,'former','second','hidden-hash');
  INSERT INTO accounts(id,name,platform,type,credentials) VALUES
   (1,'account label','fixture','fixture','{"fixture":"hidden-account"}'),
   (2,'removed account','fixture','fixture','{}');
  INSERT INTO groups(id,name,i18n) VALUES (101,'original','{"en":{"name":"translated"}}'),(102,'removed group','{}');
  INSERT INTO api_keys(id,user_id,key,name) VALUES
   (1,1,'hidden-key','key label'),(2,2,'former-key','removed key'),(3,2,'other-key','other label');
  INSERT INTO usage_logs(id,user_id,api_key_id,account_id,group_id,request_id,model,requested_model,
   upstream_model,upstream_request_id,input_tokens,output_tokens,cache_read_tokens,
   actual_cost,total_cost,account_rate_multiplier,billing_snapshot,created_at) VALUES
   (1,1,1,1,101,'client:fixture-match','wire','public','sent','receipt-one',11,3,2,
    0.125,0.25,0.5,'{"version":1,"charge_kind":"upstream_rejection","fixed_charge":0.125}','2025-01-01 01:00Z'),
   (2,2,2,2,102,'fixture-match','wire','public','sent','receipt-two',0,0,0,
    0,0,NULL,NULL,'2025-01-01 01:00Z'),
   (3,1,1,1,NULL,'fixture-empty','wire','public','sent',NULL,0,0,0,
    0,0,NULL,NULL,'2025-01-01 01:00Z'),
   (4,1,3,1,101,'fixture-mismatch','wire','public','sent',NULL,0,0,0,
    0,0,NULL,NULL,'2025-01-01 01:00Z');
  UPDATE users SET deleted_at=now() WHERE id=2;
  UPDATE accounts SET deleted_at=now() WHERE id=2;
  UPDATE api_keys SET deleted_at=now() WHERE id=2;
  UPDATE groups SET deleted_at=now() WHERE id=102;
  INSERT INTO users(id,email,password_hash) SELECT n,'person-'||n,'' FROM generate_series(1001,4096) n;
  INSERT INTO groups(id,name) SELECT n,'group-'||n FROM generate_series(1001,4096) n;
  INSERT INTO accounts(id,name,platform,type) SELECT n,'label-'||n,'fixture','fixture' FROM generate_series(1001,4096) n;
  INSERT INTO api_keys(id,user_id,key,name) SELECT n,1,'key-'||n,'label-'||n FROM generate_series(1001,4096) n;
  ANALYZE users;
  ANALYZE api_keys;
  ANALYZE groups;
  ANALYZE accounts;
  CREATE ROLE fixture_full;
  GRANT SELECT ON api_keys, groups, usage_logs TO fixture_full;
  GRANT SELECT(id,email,username,role,balance,frozen_balance,concurrency,status,last_active_at,created_at,
               updated_at,balance_notify_enabled,balance_notify_threshold_type,balance_notify_threshold,
               balance_notify_extra_emails,total_recharged,rpm_limit,deleted_at) ON users TO fixture_full;
  GRANT SELECT(id,name,deleted_at) ON accounts TO fixture_full;
  CREATE ROLE fixture_summary;
  GRANT SELECT ON usage_logs TO fixture_summary;
  GRANT SELECT(id,username,email,deleted_at) ON users TO fixture_summary;
  GRANT SELECT(id,name,deleted_at,user_id) ON api_keys TO fixture_summary;
  GRANT SELECT(id,name,deleted_at) ON accounts TO fixture_summary;
  GRANT SELECT(id,name,i18n,deleted_at) ON groups TO fixture_summary;
  CREATE ROLE fixture_self;
  GRANT SELECT ON usage_logs TO fixture_self;
  GRANT SELECT(id,name,deleted_at,user_id) ON api_keys TO fixture_self;
  GRANT SELECT(id,name,i18n,deleted_at) ON groups TO fixture_self;
  CREATE ROLE fixture_flat;
  GRANT SELECT ON usage_logs TO fixture_flat;
 `)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	queries := &usageListQueries{DB: db}
	// Even with an available pool, every read must go through the wrapper.
	wrapped := newUsageLogRepositoryWithSQL(client, queries)
	wrapped.db = db
	usage := service.NewUsageService(wrapped, nil, nil, nil)
	keys := service.NewAPIKeyService(NewAPIKeyRepository(client, db), nil, nil, nil, nil, nil, nil)
	router := gin.New()
	a := admin.NewUsageHandler(usage, nil, nil, nil)
	router.GET("/admin/usage", a.ListWithDiagnostics(func(_ context.Context, f usagestats.UsageLogFilters) (usagestats.RequestAliases, error) {
		if f.RequestLookup == "alias-only" {
			return usagestats.RequestAliases{1: "response"}, nil
		}
		return nil, nil
	}))
	u := handler.NewUsageHandler(usage, keys, nil, nil, nil)
	owner := func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1}) }
	router.GET("/usage", owner, u.List)
	router.GET("/usage/:id", owner, u.GetByID)
	type page struct {
		Items    []map[string]any `json:"items"`
		Total    int              `json:"total"`
		Lower    bool             `json:"total_is_lower_bound"`
		Revision string           `json:"request_match_revision"`
	}
	request := func(ctx context.Context, path string, code int) []byte {
		t.Helper()
		queries.statements = nil
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		req.Header.Set("Accept-Language", "en-GB")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, code, w.Code, path)
		return w.Body.Bytes()
	}
	list := func(ctx context.Context, path string) page {
		t.Helper()
		var body struct{ Data page }
		raw := request(ctx, path, http.StatusOK)
		require.NoError(t, json.Unmarshal(raw, &body))
		require.NotNil(t, body.Data.Items)
		require.NotContains(t, string(raw), "hidden-account")
		return body.Data
	}
	const exact = "/admin/usage?request_lookup=fixture-match&sort_by=id&sort_order=asc&page_size=1"
	const personal = "/usage?request_id=fixture-match&user_id=2"
	exec("SET ROLE fixture_full")
	full := list(ctx, exact)
	fullUser := list(ctx, personal)
	require.Empty(t, full.Items[0]["api_key"].(map[string]any)["key"])
	require.Contains(t, full.Items[0]["user"], "balance")
	require.Equal(t, "account label", full.Items[0]["account"].(map[string]any)["name"])
	require.Equal(t, "hidden-key", list(ctx, "/admin/usage?model=public&sort_by=id&sort_order=asc").Items[0]["api_key"].(map[string]any)["key"])
	exec("RESET ROLE")
	exec("SET ROLE fixture_summary")
	compare := func(before, after page) {
		t.Helper()
		require.Equal(t, before.Revision, after.Revision)
		require.NotEmpty(t, after.Revision)
		require.Equal(t, before.Total, after.Total)
		require.Equal(t, before.Lower, after.Lower)
		require.Len(t, after.Items, len(before.Items))
		for i := range before.Items {
			for _, k := range []string{"api_key", "group", "account", "user", "subscription"} {
				delete(before.Items[i], k)
				delete(after.Items[i], k)
			}
			require.Equal(t, before.Items[i], after.Items[i])
		}
	}
	first := list(ctx, exact+"&view=summary")
	require.True(t, first.Lower)
	queries.checkPageIDs(t)
	require.Len(t, queries.statements, 3)
	require.Equal(t, adminUsageListLabelsSQL, queries.statements[2])
	queries.checkLabelPlan(t, adminUsageListLabelsSQL, "users", "accounts", "api_keys", "groups")
	row := first.Items[0]
	require.Equal(t, map[string]any{"id": float64(1), "name": "key label"}, row["api_key"])
	require.Equal(t, map[string]any{"id": float64(1), "name": "account label"}, row["account"])
	require.Equal(t, map[string]any{"id": float64(101), "name": "original"}, row["group"])
	require.Equal(t, map[string]any{"id": float64(1), "email": "owner", "username": "first"}, row["user"])
	require.NotContains(t, row, "subscription")
	require.Equal(t, "client", row["request_match"])
	compare(full, first)
	second := list(ctx, exact+"&view=summary&page=2")
	require.Equal(t, first.Revision, second.Revision)
	require.False(t, second.Lower)
	require.Len(t, second.Items, 1)
	row = second.Items[0]
	require.Equal(t, "former", row["user"].(map[string]any)["email"])
	require.Contains(t, row["user"], "deleted_at")
	for _, name := range []string{"api_key", "account", "group"} {
		require.NotContains(t, row, name)
	}
	require.EqualValues(t, 2, row["account_id"])
	require.Empty(t, list(ctx, exact+"&view=summary&page=3").Items)
	require.NotContains(t, queries.statements, adminUsageListLabelsSQL)
	require.Equal(t, "response", list(ctx, "/admin/usage?view=summary&request_lookup=alias-only").Items[0]["request_match"])
	require.NotContains(t, list(ctx, "/admin/usage?view=summary&usage_log_id=3").Items[0], "group")
	browse := list(ctx, "/admin/usage?view=summary&page_size=1&sort_by=id&sort_order=asc")
	require.True(t, browse.Lower)
	require.Len(t, queries.statements, 2)
	queries.checkPageIDs(t)
	precise := list(ctx, "/admin/usage?view=summary&page_size=1&exact_total=true")
	require.False(t, precise.Lower)
	require.Equal(t, 4, precise.Total)
	const prefix = "?view=summary&request_prefix=fixture-&start_date=2025-01-01&end_date=2025-01-01&timezone=UTC"
	require.Len(t, list(ctx, "/admin/usage"+prefix).Items, 4)
	exec("RESET ROLE")
	exec("SET ROLE fixture_self")
	require.Len(t, list(ctx, "/usage"+prefix).Items, 3)
	own := list(ctx, personal+"&view=summary")
	require.Len(t, own.Items, 1)
	require.Equal(t, personalUsageListLabelsSQL, queries.statements[len(queries.statements)-1])
	queries.checkLabelPlan(t, personalUsageListLabelsSQL, "api_keys", "groups")
	row = own.Items[0]
	require.EqualValues(t, 1, row["user_id"])
	require.Equal(t, "translated", row["group"].(map[string]any)["name"])
	require.Equal(t, map[string]any{"id": float64(1), "name": "key label"}, row["api_key"])
	for _, field := range []string{"account", "account_rate_multiplier", "user", "upstream_request_id", "upstream_model", "subscription"} {
		require.NotContains(t, row, field)
	}
	require.Equal(t, "content_rejection", row["billing_snapshot"].(map[string]any)["charge_kind"])
	compare(fullUser, own)
	require.NotContains(t, list(ctx, "/usage?view=summary&request_id=fixture-mismatch").Items[0], "api_key")
	require.Len(t, list(ctx, "/usage?view=summary&api_key_id=1").Items, 2)
	request(ctx, "/usage?view=summary&api_key_id=3", http.StatusForbidden)
	request(ctx, "/usage?view=summary&request_lookup=fixture-match", http.StatusBadRequest)
	request(ctx, "/usage/2?view=summary", http.StatusForbidden)
	require.Contains(t, string(request(ctx, "/usage/1?view=summary", http.StatusOK)), "client:fixture-match")
	exec("RESET ROLE")
	exec("SET ROLE fixture_flat")
	scoped := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{GlobalPermissions: []string{"usage.read"}}})
	for _, suffix := range []string{"", "&view=summary"} {
		flat := list(scoped, exact+suffix)
		require.Len(t, flat.Items, 1)
		for _, field := range []string{"user", "api_key", "group", "account", "subscription", "upstream_request_id", "request_match"} {
			require.NotContains(t, flat.Items[0], field)
		}
		require.Len(t, queries.statements, 1)
	}
	exec("RESET ROLE")
	require.Nil(t, wrapped.listLabels.personal.Load())
	require.Nil(t, wrapped.listLabels.admin.Load())
	checkUsageListLabelStatements(t, db, client)
}

// The fixture uses a single connection, so PostgreSQL can identify both
// physical statements across reads, role changes and renames.
func checkUsageListLabelStatements(t *testing.T, db *sql.DB, client *dbent.Client) {
	t.Helper()
	ctx := t.Context()
	repo := newUsageLogRepositoryWithSQL(client, db)
	exec := func(query string) {
		t.Helper()
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err)
	}
	prepared := func(text string) (string, int) {
		t.Helper()
		var name string
		var uses int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT name,custom_plans+generic_plans
            FROM pg_prepared_statements WHERE statement=$1`, text).Scan(&name, &uses))
		return name, uses
	}
	page := pagination.DefaultPagination()
	read := func(owner, id int64, language string) *usagestats.UsageListSummary {
		t.Helper()
		view := &usagestats.UsageListSummary{Admin: owner == 0, Language: language}
		logs, _, err := repo.ListWithFilters(ctx, page, UsageLogFilters{UserID: owner, UsageLogID: id, ListSummary: view})
		require.NoError(t, err)
		require.Len(t, logs, 1)
		return view
	}
	exec("SET ROLE fixture_summary")
	adminView := read(0, 1, "")
	require.Equal(t, "first", adminView.Users[1].Username)
	require.Equal(t, "account label", adminView.Accounts[1].Name)
	require.Nil(t, repo.listLabels.personal.Load())
	adminStmt, adminUses := prepared(adminUsageListLabelsSQL)
	exec("RESET ROLE; SET ROLE fixture_self")
	own := read(1, 1, "en-GB")
	require.Equal(t, "key label", own.Keys[1].Name)
	require.Equal(t, "translated", own.Groups[101].Name)
	require.Nil(t, own.Users)
	personalStmt, personalUses := prepared(personalUsageListLabelsSQL)
	require.NotEqual(t, adminStmt, personalStmt)
	// Access to a prepared statement cannot preserve a previous role's grants.
	_, _, err := repo.ListWithFilters(ctx, page, UsageLogFilters{UsageLogID: 1, ListSummary: &usagestats.UsageListSummary{Admin: true}})
	var denied *pq.Error
	require.ErrorAs(t, err, &denied)
	require.Equal(t, pq.ErrorCode("42501"), denied.Code)
	require.Nil(t, read(1, 4, "").Keys[3])
	exec("RESET ROLE; SET ROLE fixture_flat")
	flat := &usagestats.UsageListSummary{Admin: true}
	scoped := adminaccess.WithPrincipal(ctx, &adminaccess.Principal{})
	rows, _, err := repo.ListWithFilters(scoped, page, UsageLogFilters{UsageLogID: 1, ListSummary: flat})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Nil(t, flat.Users)
	require.Nil(t, flat.Keys)
	exec(`RESET ROLE;
        UPDATE users SET username='renamed',email='changed' WHERE id=1;
        UPDATE accounts SET name='updated account' WHERE id=1;
        UPDATE api_keys SET name='updated key' WHERE id=1;
        UPDATE groups SET name='updated group',i18n='{"en":{"name":"updated translation"}}' WHERE id=101`)
	fresh := read(0, 1, "")
	require.Equal(t, "renamed", fresh.Users[1].Username)
	require.Equal(t, "changed", fresh.Users[1].Email)
	require.Equal(t, "updated account", fresh.Accounts[1].Name)
	require.Equal(t, "updated group", fresh.Groups[101].Name)
	require.Equal(t, "updated key", read(1, 1, "").Keys[1].Name)
	require.Equal(t, "updated translation", read(1, 1, "en-GB").Groups[101].Name)
	require.Equal(t, "updated group", read(1, 1, "").Groups[101].Name)
	require.Equal(t, "translated", own.Groups[101].Name)
	removed := read(0, 2, "")
	require.NotNil(t, removed.Users[2].DeletedAt)
	require.Nil(t, removed.Keys[2])
	require.Nil(t, removed.Groups[102])
	require.Nil(t, removed.Accounts[2])
	name, uses := prepared(adminUsageListLabelsSQL)
	require.Equal(t, adminStmt, name)
	require.Greater(t, uses, adminUses)
	name, uses = prepared(personalUsageListLabelsSQL)
	require.Equal(t, personalStmt, name)
	require.Greater(t, uses, personalUses)

	// Observe both the row and its label in the same uncommitted transaction.
	// An accidental pool escape would also wait for this sole connection.
	txCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := db.BeginTx(txCtx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(txCtx, `UPDATE usage_logs SET model='pending' WHERE id=1;
        UPDATE api_keys SET name='pending label' WHERE id=1`)
	require.NoError(t, err)
	txRepo := &usageLogRepository{sql: tx, db: db}
	view := &usagestats.UsageListSummary{}
	logs, _, err := txRepo.ListWithFilters(txCtx, page, UsageLogFilters{UserID: 1, UsageLogID: 1, ListSummary: view})
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.Equal(t, "pending", logs[0].Model)
	require.Equal(t, "pending label", view.Keys[1].Name)
	require.Nil(t, txRepo.listLabels.personal.Load())
	require.NoError(t, tx.Rollback())
	require.Equal(t, "updated key", read(1, 1, "").Keys[1].Name)

	// Reuse the personal statement for a different owner of the same key.
	// Both the ownership predicate and the locale are request-specific.
	exec(`UPDATE api_keys SET user_id=1001 WHERE id=1;
        INSERT INTO usage_logs(id,user_id,api_key_id,account_id,group_id,request_id,model)
        VALUES(5,1001,1,1,101,'fixture-owner-change','wire')`)
	require.Nil(t, read(1, 1, "").Keys[1])
	require.Equal(t, "updated key", read(1001, 5, "en-GB").Keys[1].Name)
	require.Nil(t, read(1, 1, "en-GB").Keys[1])

	exec("UPDATE api_keys SET deleted_at=now() WHERE id=1")
	require.Nil(t, read(1001, 5, "").Keys[1])
	require.Nil(t, read(0, 1, "").Keys[1])
}
