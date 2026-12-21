//go:build integration

package sourcesdiagnostics

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestResolveUsageLogID(t *testing.T) {
	db := temporaryDB(t)
	h := &Handler{db: db, queries: make(chan struct{}, 1)}
	lookup := func(term string, want int64) {
		t.Helper()
		got, err := h.ResolveUsageLogID(t.Context(), term)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	lookup("gateway-id", 1)
	lookup("legacy", 2)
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
	lookup("gateway-id", 1)
	lookup("up-distinct", 1)
	lookup("other-account", 0)
	lookup("other-key", 0)
	exec("UPDATE sources_timing_samples SET request_id='conflict' WHERE slot=1")
	lookup("gateway-id", 0)
	lookup("conflict", 0)
	exec("UPDATE sources_timing_samples SET request_id='gateway-id' WHERE slot IN (1,2)")
	lookup("gateway-id", 0)
	exec("DELETE FROM sources_timing_samples WHERE slot=2")
	exec("UPDATE sources_timing_samples SET created_at=now()-interval '25 hours' WHERE slot=1")
	lookup("up-distinct", 0)
	exec("UPDATE usage_logs SET created_at=now()-interval '8 days' WHERE id=1")
	lookup("gateway-id", 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := h.ResolveUsageLogID(ctx, "gateway-id")
	require.ErrorIs(t, err, context.Canceled)
	h.queries <- struct{}{}
	_, err = h.ResolveUsageLogID(t.Context(), "gateway-id")
	require.Error(t, err)
}
