//go:build integration

package sourcesdiagnostics

import (
	"context"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestResolveUsageLogID(t *testing.T) {
	db := temporaryDB(t)
	h := &Handler{db: db, queries: make(chan struct{}, 1)}
	lookup := func(term string, want int64) {
		t.Helper()
		got, err := h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{RequestLookup: term})
		require.NoError(t, err)
		if want == 0 {
			require.Empty(t, got, term)
		} else {
			require.Len(t, got, 1, term)
			require.NotEmpty(t, got[want], term)
		}
	}
	lookup("gateway-id", 1)
	lookup("legacy", 2)
	lookup("previous-id", 1)
	lookup("not-found", 0)
	lookup("unlinked", 0)
	lookup("client:shared", 0)
	lookup("local:legacy", 0)
	lookup("sk-synthetic-rejected", 0)
	exec := func(query string) { t.Helper(); _, err := db.Exec(query); require.NoError(t, err) }
	exec(`INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,client_request_id,usage_request_id,upstream_request_id,stream,outcome,attempt_count)
 VALUES(1,'slow',true,1,1,'gateway-id','shared','client:shared','up-distinct',true,'completed',1),
 (2,'slow',true,1,2,'other-account','shared','client:shared','up-other',true,'completed',1),
 (3,'slow',true,2,1,'other-key','shared','client:shared','up-reused',true,'completed',1)`)
	// A second gateway alias on a different account contradicts both
	// observations, despite having the same key and billing request.
	lookup("gateway-id", 0)
	lookup("up-distinct", 0)
	lookup("other-account", 0)
	lookup("other-key", 0)
	exec("DELETE FROM sources_timing_samples WHERE slot=2")
	lookup("gateway-id", 1)
	lookup("up-distinct", 1)
	exec("UPDATE sources_timing_samples SET request_id='conflict' WHERE slot=1")
	lookup("gateway-id", 0)
	lookup("conflict", 0)
	exec("UPDATE sources_timing_samples SET request_id='gateway-id' WHERE slot=1")
	exec(`INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,client_request_id,usage_request_id,upstream_request_id,stream,outcome,attempt_count)
 VALUES(2,'slow',true,1,2,'gateway-id','shared','client:shared','up-other',true,'completed',1)`)
	lookup("gateway-id", 0)
	exec("DELETE FROM sources_timing_samples WHERE slot=2")
	exec("UPDATE sources_timing_samples SET created_at=now()-interval '25 hours' WHERE slot=1")
	lookup("up-distinct", 0)
	exec("UPDATE usage_logs SET created_at=now()-interval '8 days' WHERE id=1")
	lookup("gateway-id", 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := h.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "gateway-id"})
	require.ErrorIs(t, err, context.Canceled)
	h.queries <- struct{}{}
	_, err = h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{RequestLookup: "gateway-id"})
	require.Error(t, err)
}

func TestUsageAliasProbeBounds(t *testing.T) {
	db := temporaryDB(t)
	h := &Handler{db: db, queries: make(chan struct{}, 1)}
	_, err := db.Exec(`INSERT INTO ops_error_logs(api_key_id,account_id,request_id,error_phase,error_type,created_at)
 SELECT 2,1,'event-'||i,'upstream','upstream_error',now()-i*interval '1 millisecond' FROM generate_series(1,12000)i;
 UPDATE ops_error_logs SET created_at=now()-interval '1 hour' WHERE request_id='gateway-id';
 INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,stream,outcome,attempt_count,created_at)
 SELECT i,'normal',false,2,1,'sample-'||i,false,'completed',CASE WHEN i%3=0 THEN 2 ELSE 1 END,
  now()-i*interval '1 millisecond' FROM generate_series(1,12000)i;
 ANALYZE ops_error_logs; ANALYZE sources_timing_samples;`)
	require.NoError(t, err)
	for _, src := range []string{trace, ops} {
		rows, err := db.QueryContext(t.Context(), "EXPLAIN (COSTS OFF) "+usageSeedQuery(src, false),
			24, 0, 0, pq.Array([]string{"missing-identity"}), maxCandidates+1)
		require.NoError(t, err)
		var plan []string
		for rows.Next() {
			var line string
			require.NoError(t, rows.Scan(&line))
			plan = append(plan, line)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		require.NotContains(t, strings.Join(plan, "\n"), "Seq Scan on sources_timing_samples")
		require.NotContains(t, strings.Join(plan, "\n"), "Seq Scan on ops_error_logs")
	}
	// The same old error is searchable by its indexed gateway identity, but
	// cannot be discovered by unbounded probing of its nested events.
	got, err := h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{RequestLookup: "gateway-id"})
	require.NoError(t, err)
	require.Equal(t, usagestats.RequestAliases{1: "gateway"}, got)
	got, err = h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{RequestLookup: "previous-id"})
	require.NoError(t, err)
	require.Empty(t, got)
	_, err = db.Exec(`UPDATE sources_timing_samples SET request_id='too-many' WHERE slot<=1001`)
	require.NoError(t, err)
	got, err = h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{RequestLookup: "too-many"})
	require.ErrorIs(t, err, usagestats.ErrRequestTooBroad)
	require.Empty(t, got)
	got, err = h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{UserID: 1, PersonalRequestID: "too-many"})
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestUsageAliasesKeepVerifiedScopes(t *testing.T) {
	db := temporaryDB(t)
	h := &Handler{db: db, queries: make(chan struct{}, 1)}
	exec := func(query string) { t.Helper(); _, err := db.Exec(query); require.NoError(t, err) }
	exec(`INSERT INTO users(email,password_hash) VALUES ('other-fixture','');
 INSERT INTO api_keys(user_id,key,name) VALUES (1,'fixture-sibling','fixture'), (2,'fixture-other','fixture');
 INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model) VALUES
 (1,2,1,'client:shared','fixture'),(2,3,1,'client:shared','fixture');
 INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,client_request_id,usage_request_id,upstream_request_id,stream,outcome,attempt_count,attempts)
 SELECT k,'retry',false,k,1,'gateway-id','shared','client:shared','last-hop',false,'completed',2,
 '[{"index":1,"account_id":9,"upstream_request_id":"early-hop"},{"index":2,"account_id":1,"upstream_request_id":"last-hop"}]'::jsonb
 FROM generate_series(1,3) k`)
	check := func(f usagestats.UsageLogFilters, want usagestats.RequestAliases) {
		t.Helper()
		got, err := h.ResolveUsageLogID(t.Context(), f)
		require.NoError(t, err)
		if len(want) == 0 {
			require.Empty(t, got)
		} else {
			require.Equal(t, want, got)
		}
	}
	check(usagestats.UsageLogFilters{RequestLookup: "gateway-id"}, usagestats.RequestAliases{1: "gateway", 4: "gateway", 5: "gateway"})
	check(usagestats.UsageLogFilters{RequestLookup: "early-hop"}, usagestats.RequestAliases{1: "attempt", 4: "attempt", 5: "attempt"})
	check(usagestats.UsageLogFilters{RequestLookup: "last-hop", APIKeyID: 3}, usagestats.RequestAliases{5: "diagnostic"})
	check(usagestats.UsageLogFilters{RequestLookup: "early-hop", AccountID: 9}, nil)
	check(usagestats.UsageLogFilters{UserID: 1, PersonalRequestID: "gateway-id"}, usagestats.RequestAliases{1: "gateway", 4: "gateway"})
	check(usagestats.UsageLogFilters{UserID: 1, APIKeyID: 3, PersonalRequestID: "gateway-id"}, nil)
	check(usagestats.UsageLogFilters{UserID: 1, PersonalRequestID: "early-hop"}, nil)
	check(usagestats.UsageLogFilters{UserID: 1, PersonalRequestID: "last-hop"}, nil)
	// Only separately recorded scalar fields on the verified final attempt
	// identify message/response aliases. An earlier attempt is not the result.
	exec(`UPDATE sources_timing_samples SET attempts=jsonb_set(jsonb_set(attempts,
 '{1,message_id}','"answer-identity"'),'{1,response_id}','"completion-identity"') WHERE slot=1;
 UPDATE sources_timing_samples SET attempts=jsonb_set(attempts,'{0,message_id}','"answer-identity"') WHERE slot=2;
 UPDATE sources_timing_samples SET attempts=jsonb_set(attempts,'{1,message_id}','["answer-identity","other"]') WHERE slot=3`)
	check(usagestats.UsageLogFilters{UserID: 1, PersonalRequestID: "answer-identity"}, usagestats.RequestAliases{1: "message"})
	check(usagestats.UsageLogFilters{RequestLookup: "answer-identity"}, usagestats.RequestAliases{1: "message"})
	check(usagestats.UsageLogFilters{RequestLookup: "completion-identity"}, usagestats.RequestAliases{1: "response"})
	exec(`UPDATE sources_timing_samples SET attempts=jsonb_set(attempts,'{1,account_id}','7') WHERE slot=1`)
	check(usagestats.UsageLogFilters{RequestLookup: "answer-identity"}, nil)
	check(usagestats.UsageLogFilters{RequestLookup: "early-hop", APIKeyID: 1}, nil)
	exec(`UPDATE sources_timing_samples SET attempts=jsonb_set(jsonb_set(attempts,'{1,account_id}','1'),'{0,index}','2') WHERE slot=1`)
	check(usagestats.UsageLogFilters{RequestLookup: "answer-identity"}, nil)
	exec(`UPDATE sources_timing_samples SET attempts=jsonb_set(jsonb_set(attempts,'{0,index}','1'),'{1,response_id}','"answer-identity"') WHERE slot=1`)
	check(usagestats.UsageLogFilters{RequestLookup: "answer-identity"}, nil)
	_, err := h.ResolveUsageLogID(t.Context(), usagestats.UsageLogFilters{PersonalRequestID: "gateway-id"})
	require.Error(t, err)
	ctx := adminaccess.WithPrincipal(t.Context(), &adminaccess.Principal{})
	matches, err := h.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "gateway-id"})
	require.NoError(t, err)
	require.Empty(t, matches)

	// A second observation with the same billing identity invalidates just
	// that scope. A contradictory client ID must not bind the other user's row.
	exec(`INSERT INTO sources_timing_samples(slot,reason,slow,api_key_id,account_id,request_id,client_request_id,usage_request_id,stream,outcome,attempt_count)
 VALUES(4,'retry',false,2,1,'another-gateway','shared','client:shared',false,'completed',1);
 UPDATE sources_timing_samples SET client_request_id='contradiction' WHERE slot=3`)
	check(usagestats.UsageLogFilters{RequestLookup: "early-hop"}, usagestats.RequestAliases{1: "attempt"})
	exec("UPDATE ops_error_logs SET user_id=2 WHERE request_id='gateway-id'")
	check(usagestats.UsageLogFilters{RequestLookup: "early-hop"}, nil)
	exec("UPDATE ops_error_logs SET user_id=1 WHERE request_id='gateway-id'; UPDATE sources_timing_samples SET created_at=now()-interval '2 hours'")
	h.config.Store(&policy{RetentionHours: 1})
	check(usagestats.UsageLogFilters{RequestLookup: "early-hop"}, nil)
	check(usagestats.UsageLogFilters{RequestLookup: "not-found"}, nil)
}
