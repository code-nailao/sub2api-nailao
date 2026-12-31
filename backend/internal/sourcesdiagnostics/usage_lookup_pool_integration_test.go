//go:build integration

package sourcesdiagnostics

import (
	"context"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
)

func TestUsageAliasPoolIndependentLookupAndFreshness(t *testing.T) {
	db := temporaryDB(t)
	db.SetMaxOpenConns(32)
	h := New(db)
	defer h.Stop()
	// Occupy the heavyweight timeline slots without occupying the database.
	for i := 0; i < cap(h.queries); i++ {
		h.queries <- struct{}{}
	}
	defer func() {
		for len(h.queries) > 0 {
			<-h.queries
		}
	}()
	f := usagestats.UsageLogFilters{RequestLookup: "gateway-id"}
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := h.ResolveUsageLogID(cancelCtx, f)
	require.ErrorIs(t, err, context.Canceled)
	start := make(chan struct{})
	errs := make(chan error, 32)
	var all sync.WaitGroup
	for i := 0; i < 32; i++ {
		all.Add(1)
		go func() {
			defer all.Done()
			<-start
			filter := f
			err := filter.ResolveRequestAliases(t.Context(), h.ResolveUsageLogID)
			if err != nil || filter.RequestMatch == nil || filter.RequestMatch.Incomplete || len(filter.RequestAliases) != 1 || filter.RequestAliases[1] != "gateway" {
				errs <- fmt.Errorf("missing or incomplete lookup: %w", err)
			}
		}()
	}
	close(start)
	all.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	// Reuse both parameter shapes. A prepared plan must never reuse the result.
	for i := 0; i < 10; i++ {
		for _, query := range []usagestats.UsageLogFilters{{RequestLookup: "resp_no_match"}, {UserID: 1, PersonalRequestID: "resp_no_match"}, {UserID: 2, PersonalRequestID: "gateway-id"}} {
			got, err := h.ResolveUsageLogID(t.Context(), query)
			require.NoError(t, err)
			require.Empty(t, got)
		}
	}
	_, err = db.Exec("UPDATE usage_logs SET created_at=now()-interval '8 days' WHERE id=1")
	require.NoError(t, err)
	got, err := h.ResolveUsageLogID(t.Context(), f)
	require.NoError(t, err)
	require.Empty(t, got)
	require.Empty(t, h.lookups.slots)
	require.Empty(t, h.lookups.waiting)
	h.lookups.mu.Lock()
	n := len(h.lookups.statements)
	h.lookups.mu.Unlock()
	require.Equal(t, 4, n)
	h.Stop()
	_, err = h.ResolveUsageLogID(t.Context(), f)
	require.ErrorIs(t, err, errLookupBusy)
}
