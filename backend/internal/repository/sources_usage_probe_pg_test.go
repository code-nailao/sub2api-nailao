//go:build integration || dashboardpg

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestUsageExactProbesPostgres(t *testing.T) {
	ctx := t.Context()
	db := sourcesTemporaryPostgres(t)
	// Plans and counters belong to the physical session.
	db.SetMaxOpenConns(1)
	require.NoError(t, ApplyMigrations(ctx, db))
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	seedUsageExactProbes(t, db)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	repo := newUsageLogRepositoryWithSQL(client, db)
	prepared := service.NewUsageService(repo, nil, nil, nil)
	// The alternate executor runs the same SQL without a named statement.
	plain := service.NewUsageService(newUsageLogRepositoryWithSQL(client, struct{ sqlExecutor }{db}), nil, nil, nil)
	first := pagination.PaginationParams{Page: 1, PageSize: 20, SortBy: "created_at"}
	type result struct {
		rows    []service.UsageLog
		page    *pagination.PaginationResult
		aliases usagestats.RequestAliases
		state   *usagestats.RequestMatchState
	}
	read := func(ctx context.Context, svc *service.UsageService, f UsageLogFilters, page pagination.PaginationParams, aliases usagestats.RequestAliases) result {
		t.Helper()
		rows, p, err := svc.ListWithRequestAliases(ctx, page, &f, func(context.Context, UsageLogFilters) (usagestats.RequestAliases, error) {
			return aliases, nil
		})
		require.NoError(t, err)
		return result{rows, p, f.RequestAliases, f.RequestMatch}
	}
	var mode string
	require.NoError(t, db.QueryRow("SHOW plan_cache_mode").Scan(&mode))
	require.Equal(t, "auto", mode)
	for i, term := range []string{"shared", "shared", "msg_shared"} {
		var aliases usagestats.RequestAliases
		if i == 1 {
			aliases = make(usagestats.RequestAliases)
			for id := int64(1); id <= 55; id++ {
				aliases[id] = "gateway"
			}
		}
		for range 8 {
			got := read(ctx, prepared, UsageLogFilters{RequestLookup: term}, first, aliases)
			require.True(t, got.page.TotalIsLowerBound)
			require.True(t, got.state.Incomplete)
			require.Empty(t, got.state.Revision)
		}
		if aliases != nil {
			aliases = usagestats.RequestAliases{999999: "gateway"}
		}
		for j := range 56 {
			miss := fmt.Sprintf("%s-%d", term, j)
			got := read(ctx, prepared, UsageLogFilters{RequestLookup: miss}, first, aliases)
			require.Empty(t, got.rows)
			require.NotEmpty(t, got.state.Revision)
		}
		checkUsageProbePlan(t, db, i)
	}

	// Reuse the statement after a miss, but read new rows and new evidence.
	f := UsageLogFilters{RequestLookup: "msg_fresh"}
	before := read(ctx, prepared, f, first, nil)
	require.Empty(t, before.rows)
	exec("UPDATE usage_logs SET message_id_digest=$1, message_digest_checked=true WHERE id IN (4,20008)", timing.MessageIDDigest(f.RequestLookup))
	exec("UPDATE usage_logs SET request_id='client:msg_fresh' WHERE id=2; UPDATE usage_logs SET upstream_request_id='msg_fresh' WHERE id=3")
	after := read(ctx, prepared, f, first, nil)
	require.Len(t, after.rows, 4)
	require.Equal(t, usagestats.RequestAliases{4: "message", 20008: "message"}, after.aliases)
	require.NotEqual(t, before.state.Revision, after.state.Revision)
	require.Equal(t, usagestats.MessageUsageOnly, after.state.Coverage)
	require.Equal(t, read(ctx, plain, f, first, nil), after)
	small := pagination.PaginationParams{Page: 2, PageSize: 1, SortBy: "created_at"}
	require.Equal(t, after.state, read(ctx, prepared, f, small, nil).state)
	export := first
	export.PageSize = 100
	require.Equal(t, after.state, read(ctx, prepared, f, export, nil).state)
	start, end := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for _, scope := range []UsageLogFilters{
		{}, // ordinary browsing
		{RequestLookup: f.RequestLookup, UserID: 1},
		{RequestLookup: f.RequestLookup, APIKeyID: 1, AccountID: 1},
		{RequestLookup: f.RequestLookup, UsageLogID: 4},
		{PersonalRequestID: f.RequestLookup, UserID: 1},
		{PersonalRequestID: f.RequestLookup, UserID: 1, StartTime: &start, EndTime: &end},
		{RequestPrefix: "msg_fres", UserID: 1, StartTime: &start, EndTime: &end},
		{RequestID: "client:msg_fresh"},
	} {
		require.Equal(t, read(ctx, plain, scope, first, nil), read(ctx, prepared, scope, first, nil))
	}
	for _, sort := range []string{"created_at", "model", "id"} {
		p := pagination.PaginationParams{Page: 1, PageSize: 20, SortBy: sort, SortOrder: "asc"}
		require.Equal(t, read(ctx, plain, f, p, nil), read(ctx, prepared, f, p, nil))
	}
	restricted := read(adminaccess.WithPrincipal(ctx, &adminaccess.Principal{}), prepared, f, first, nil)
	require.Len(t, restricted.rows, 1)
	require.EqualValues(t, 2, restricted.rows[0].ID)
	require.Nil(t, restricted.state)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM pg_prepared_statements").Scan(&count))
	require.Equal(t, len(usageProbeQueries), count)

	// Dispose of the original session. database/sql should prepare again
	// when the next query gets a different physical connection.
	db.SetMaxIdleConns(0)
	db.SetMaxIdleConns(1)
	require.Equal(t, after, read(ctx, prepared, f, first, nil))
	db.SetMaxOpenConns(4)
	cold := service.NewUsageService(newUsageLogRepositoryWithSQL(client, db), nil, nil, nil)
	startReads := make(chan struct{})
	var wg sync.WaitGroup
	var failures [24]error
	for i := range failures {
		wg.Go(func() {
			<-startReads
			// Distinct parameters on the same cold template.
			id := int64(i + 10)
			filter := UsageLogFilters{RequestLookup: fmt.Sprintf("client:fixture-%d", id)}
			rows, _, err := cold.ListWithRequestAliases(ctx, first, &filter, nil)
			if err != nil {
				failures[i] = err
			} else if len(rows) != 1 || rows[0].ID != id {
				failures[i] = fmt.Errorf("unexpected result for concurrent reader %d", i)
			}
		})
	}
	close(startReads)
	wg.Wait()
	for _, err := range failures {
		require.NoError(t, err)
	}
}

// Keep one physical connection and one transaction timestamp for the whole
// fixture. Each batch gets its own statement budget and uses global row numbers.
func seedUsageExactProbes(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `INSERT INTO users(email,password_hash) SELECT 'fixture-'||n,'' FROM generate_series(1,4001)n;
        INSERT INTO accounts(name,platform,type) VALUES ('fixture','fixture','fixture');
        INSERT INTO api_keys(user_id,key,name) SELECT id,'fixture-'||id,'fixture' FROM users`)
	require.NoError(t, err)

	// Common IDs across keys make custom probes expensive enough for auto
	// to consider a generic plan. Keep most IDs unique, with one heavy owner.
	const total, batch = 135000, 5000
	for lo := 1; lo <= total; lo += batch {
		hi := min(lo+batch-1, total)
		result, err := tx.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,upstream_request_id,
            message_id_digest,model,billing_snapshot,created_at)
        SELECT uid,uid,1,
            CASE WHEN n>20000 AND n%181=0 THEN 'client:shared'
                 WHEN n>20000 AND n%181=1 THEN 'client:msg_shared'
                 ELSE 'client:fixture-'||n END,
            CASE n%120 WHEN 0 THEN 'shared' WHEN 1 THEN 'msg_shared' ELSE 'up-'||n END,
            CASE WHEN n%4=0 THEN 'm1$'||lpad(n::text,64,'0') END,
            'fixture',jsonb_build_object('fixture',repeat('x',1190)),now()-interval '1 second'*n
        FROM (SELECT n,CASE WHEN n<=20000 THEN 1 ELSE n%4000+2 END uid FROM generate_series($1::int, $2::int)n) u`, lo, hi)
		require.NoError(t, err, "usage fixture range %d..%d", lo, hi)
		written, err := result.RowsAffected()
		require.NoError(t, err)
		require.EqualValues(t, hi-lo+1, written)
	}
	_, err = tx.ExecContext(ctx, "ANALYZE usage_logs")
	require.NoError(t, err)

	var count int
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs").Scan(&count))
	require.Equal(t, total, count)
	// Check both sides of a batch boundary, the owner switch, shared IDs
	// and the last row against the same now() used for every insert.
	for _, sample := range []struct {
		id, owner         int
		request, upstream string
	}{
		{1, 1, "client:fixture-1", "msg_shared"},
		{5000, 1, "client:fixture-5000", "up-5000"},
		{5001, 1, "client:fixture-5001", "up-5001"},
		{20000, 1, "client:fixture-20000", "up-20000"},
		{20001, 3, "client:fixture-20001", "up-20001"},
		{20091, 93, "client:shared", "up-20091"},
		{20092, 94, "client:msg_shared", "up-20092"},
		{135000, 3002, "client:fixture-135000", "shared"},
	} {
		var digest any
		if sample.id%4 == 0 {
			digest = fmt.Sprintf("m1$%064d", sample.id)
		}
		var matches bool
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT user_id=$2 AND api_key_id=$2 AND account_id=1
            AND request_id=$3 AND upstream_request_id=$4 AND message_id_digest IS NOT DISTINCT FROM $5::text
            AND model='fixture' AND billing_snapshot=jsonb_build_object('fixture',repeat('x',1190))
            AND created_at=now()-interval '1 second'*id FROM usage_logs WHERE id=$1`,
			sample.id, sample.owner, sample.request, sample.upstream, digest).Scan(&matches))
		require.True(t, matches, "usage fixture row %d", sample.id)
	}
	require.NoError(t, tx.Commit())
}

func checkUsageProbePlan(t *testing.T, db *sql.DB, i int) {
	t.Helper()
	var name string
	var generic, custom int
	require.NoError(t, db.QueryRow(`SELECT name,generic_plans,custom_plans FROM pg_prepared_statements
        WHERE statement=$1`, usageProbeQueries[i]).Scan(&name, &generic, &custom))
	require.Equal(t, 64, generic+custom)
	args := []string{
		`'{"absent","client:absent","local:absent"}','absent'`,
		`'{"absent","client:absent","local:absent"}','absent','{999999}'`,
		`'{"msg_absent","client:msg_absent","local:msg_absent"}','msg_absent',` + pq.QuoteLiteral(timing.MessageIDDigest("msg_absent")),
	}
	sqlText := "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) EXECUTE " + pq.QuoteIdentifier(name) + "(" + args[i] + ")"
	var raw string
	require.NoError(t, db.QueryRow(sqlText).Scan(&raw))
	var plans []struct {
		Plan struct {
			Hits  int `json:"Shared Hit Blocks"`
			Reads int `json:"Shared Read Blocks"`
		}
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &plans))
	require.Len(t, plans, 1)
	blocks := plans[0].Plan.Hits + plans[0].Plan.Reads
	t.Logf("template=%d auto generic=%d custom=%d miss blocks=%d", i, generic, custom, blocks)
	require.Positive(t, generic, "the fixture must exercise generic plans in auto mode")
	require.False(t, strings.Contains(raw, "Seq Scan"))
	require.NotRegexp(t, `"Rows Removed by (Filter|Index Recheck)":\s*[1-9]`, raw)
	require.Contains(t, raw, "idx_usage_logs_request_")
	require.Contains(t, raw, "idx_usage_logs_upstream_request_id")
	switch i {
	case 1:
		require.Contains(t, raw, "usage_logs_pkey")
	case 2:
		require.Contains(t, raw, usageMessageIndex)
	}
	require.Less(t, blocks, 128)
}
