//go:build unit

package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"testing"
	"testing/synctest"
	"time"

	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestUsageLookupPoolBoundedAndCancellable(t *testing.T) {
	db, err := sql.Open("postgres", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, pool := range []struct{ dbLimit, slots int }{{0, 8}, {1, 1}, {12, 3}, {128, 8}} {
		db.SetMaxOpenConns(pool.dbLimit)
		reads := newLookupReads(db)
		require.Equal(t, pool.slots, cap(reads.slots))
		reads.close()
	}
	synctest.Test(t, func(t *testing.T) {
		b := &lookupReads{slots: make(chan struct{}, 1), waiting: make(chan struct{}, 1)}
		require.NoError(t, b.acquire(t.Context()))
		await := func(ctx context.Context) <-chan error {
			c := make(chan error, 1)
			go func() { c <- b.acquire(ctx) }()
			synctest.Wait()
			return c
		}
		blocked, cancel := context.WithCancel(t.Context())
		first := await(blocked)
		require.Len(t, b.waiting, 1)
		require.ErrorIs(t, b.acquire(t.Context()), errLookupBusy)
		cancel()
		synctest.Wait()
		require.ErrorIs(t, <-first, context.Canceled)
		require.ErrorIs(t, b.acquire(blocked), context.Canceled)
		require.Empty(t, b.waiting)
		before := time.Now()
		require.ErrorIs(t, b.acquire(t.Context()), errLookupBusy)
		require.Equal(t, lookupQueueWait, time.Since(before))
		next := await(t.Context())
		require.Len(t, b.waiting, 1)
		b.release()
		require.NoError(t, <-next)
		require.Empty(t, b.waiting)
		b.release()
		require.Empty(t, b.slots)
	})
}

func TestUsageLookupStatementShapes(t *testing.T) {
	require.Len(t, usageLookupStatements, 4)
	for shape, sqlText := range usageLookupStatements {
		require.Contains(t, sqlText, "WITH seeds AS MATERIALIZED")
		require.Contains(t, sqlText, "LIMIT 2")
		require.Contains(t, sqlText, "OFFSET 0")
		if shape.personal {
			require.NotContains(t, sqlText, " AS events")
			require.NotContains(t, sqlText, "THEN 'diagnostic'")
		}
		if shape.result {
			require.Contains(t, sqlText, "response_id_digest")
		} else {
			require.NotContains(t, sqlText, "response_id_digest")
		}
	}
}
