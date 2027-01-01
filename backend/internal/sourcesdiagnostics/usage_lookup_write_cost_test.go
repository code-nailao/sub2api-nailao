//go:build integration && usageperf

package sourcesdiagnostics

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Measure the extra work of changing one input at a time. Each write starts
// with the same fixture in a new database; none of these measurements is a
// latency assertion. The query regressions separately verify the read plans.
func TestSourcesUsageLookupWriteCostPostgres(t *testing.T) {
	const rows = 4096
	requests, digests := make([]string, rows), make([]string, rows)
	for i := range requests {
		requests[i] = fmt.Sprintf("client:write-cost-%06d", i)
		digests[i] = timing.MessageIDDigest(fmt.Sprintf("msg_write_cost_%06d", i))
	}
	for _, v := range []struct {
		name          string
		digest, index bool
	}{
		{"no-digest", false, false},
		{"digest-no-index", true, false},
		{"digest-indexed", true, true},
	} {
		t.Run(v.name, func(t *testing.T) {
			db := temporaryDB(t)
			ctx := t.Context()
			if v.index {
				migration, err := migrations.FS.ReadFile("327_sources_usage_message_digest_notx.sql")
				require.NoError(t, err)
				_, err = db.ExecContext(ctx, string(migration))
				require.NoError(t, err)
			}
			wal, elapsed := measureLookupWrite(t, db, func() {
				result, err := db.ExecContext(ctx, `INSERT INTO usage_logs
					(user_id,api_key_id,account_id,request_id,model,message_id_digest,message_digest_checked)
					SELECT 1,1,1,request_id,'fixture',CASE WHEN $3 THEN digest END,true
					FROM unnest($1::text[], $2::text[]) AS fixture(request_id,digest)`,
					pq.Array(requests), pq.Array(digests), v.digest)
				require.NoError(t, err)
				count, err := result.RowsAffected()
				require.NoError(t, err)
				require.EqualValues(t, rows, count)
			})
			var marked, matched, heapBytes, indexBytes int64
			require.NoError(t, db.QueryRowContext(ctx, `SELECT
				count(*) FILTER (WHERE message_digest_checked = true),
				count(*) FILTER (WHERE u.message_id_digest=f.digest),
				pg_relation_size('usage_logs'),
				COALESCE(pg_relation_size(to_regclass('idx_usage_logs_message_digest')),0)
				FROM usage_logs u JOIN unnest($1::text[], $2::text[]) AS f(request_id,digest)
				USING (request_id) WHERE u.user_id=1 AND u.api_key_id=1`,
				pq.Array(requests), pq.Array(digests)).Scan(&marked, &matched, &heapBytes, &indexBytes))
			require.EqualValues(t, rows, marked)
			if v.digest {
				require.EqualValues(t, rows, matched)
			} else {
				require.Zero(t, matched)
			}
			require.Equal(t, v.index, indexBytes > 0)
			t.Logf("usage-write rows=%d elapsed=%s wal_bytes=%d heap_bytes=%d message_index_bytes=%d",
				rows, elapsed, wal, heapBytes, indexBytes)
		})
	}
	t.Run("sample-batch", func(t *testing.T) {
		db := temporaryDB(t)
		ctx := t.Context()
		_, err := db.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model)
			SELECT 1,1,1,request_id,'fixture' FROM unnest($1::text[]) f(request_id)`, pq.Array(requests[:batchSize]))
		require.NoError(t, err)
		var firstID int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT id FROM usage_logs WHERE request_id=$1", requests[0]).Scan(&firstID))
		h := &Handler{db: db, queries: make(chan struct{}, 1)}
		batch := make([]sample, batchSize)
		for i := range batch {
			term := fmt.Sprintf("resp_write_cost_%06d", i)
			batch[i] = sample{lane: slowStart, Reason: pools[slowStart].name, Slow: true, Snapshot: timing.Snapshot{
				UserID: 1, APIKeyID: 1, AccountID: 1, UsageRequestID: requests[i],
				RequestID: fmt.Sprintf("gateway-write-%06d", i), ClientRequestID: requests[i][len("client:"):],
				StartedAt: time.Now(), Stream: true, StatusCode: 200, Outcome: timing.Completed, AttemptCount: 1,
				FirstTokenMs: new(int64(12000)), Attempts: []timing.Attempt{{
					Index: 1, AccountID: 1, StatusCode: 200, Outcome: timing.Completed,
					ResponseIDDigest: timing.ResultIDDigest(term), MessageIDDigest: digests[i],
				}},
			}}
		}
		wal, elapsed := measureLookupWrite(t, db, func() { require.NoError(t, h.insert(ctx, batch)) })
		var written, heapBytes, indexBytes int64
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*), pg_relation_size('sources_timing_samples'),
			pg_indexes_size('sources_timing_samples') FROM sources_timing_samples`).Scan(&written, &heapBytes, &indexBytes))
		require.EqualValues(t, batchSize, written)
		require.Equal(t, written, h.metrics.written.Load())
		require.Zero(t, h.metrics.limited.Load())
		for _, owner := range []int64{1, 2} {
			aliases, err := h.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{UserID: owner, PersonalRequestID: "resp_write_cost_000000"})
			require.NoError(t, err)
			if owner == 1 {
				require.Equal(t, usagestats.RequestAliases{firstID: "response"}, aliases)
			} else {
				require.Empty(t, aliases)
			}
		}
		// The sample uses typed digests. A new writer's sampled duplicate
		// must not make a legacy usage row appear to own its message.
		aliases, err := h.ResolveUsageLogID(ctx, usagestats.UsageLogFilters{RequestLookup: "msg_write_cost_000000"})
		require.NoError(t, err)
		require.Empty(t, aliases)
		var stored string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT attempts::text FROM sources_timing_samples WHERE usage_request_id=$1",
			requests[0]).Scan(&stored))
		require.Contains(t, stored, timing.ResultIDDigest("resp_write_cost_000000"))
		require.Contains(t, stored, digests[0])
		require.NotContains(t, stored, "resp_write_cost_000000")
		require.NotContains(t, stored, "msg_write_cost_000000")
		t.Logf("diagnostic-write rows=%d elapsed=%s wal_bytes=%d heap_bytes=%d all_index_bytes=%d",
			written, elapsed, wal, heapBytes, indexBytes)
	})
}

func measureLookupWrite(t *testing.T, db *sql.DB, write func()) (int64, time.Duration) {
	t.Helper()
	ctx := t.Context()
	// Start at the same checkpoint boundary to make full page writes
	// part of the measured cost in each fresh PostgreSQL fixture.
	_, err := db.ExecContext(ctx, "CHECKPOINT")
	require.NoError(t, err)
	var before string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT pg_current_wal_insert_lsn()").Scan(&before))
	start := time.Now()
	write()
	elapsed := time.Since(start)
	var wal int64
	require.NoError(t, db.QueryRowContext(ctx,
		"SELECT pg_wal_lsn_diff(pg_current_wal_insert_lsn(),$1::pg_lsn)::bigint", before).Scan(&wal))
	require.Positive(t, wal, "fixture write must generate WAL")
	return wal, elapsed
}
