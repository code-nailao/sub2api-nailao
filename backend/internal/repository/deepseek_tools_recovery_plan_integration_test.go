//go:build integration

package repository

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Use the deployed schema and indexes, but keep data and planner statistics
// local to this transaction. Do not constrain the planner's choice of paths.
func TestDeepSeekRecoveryOrderedPagesWithStatistics(t *testing.T) {
	ctx := t.Context()
	tx := testTx(t)
	// Each ordinal gives a checkpoint, an empty placeholder and settled history.
	// Ties span keys. Ready and intermediate checkpoints use different clocks.
	_, err := tx.ExecContext(ctx, `
		CREATE TEMP TABLE deepseek_usage_journal (LIKE public.deepseek_usage_journal INCLUDING ALL) ON COMMIT DROP;
		CREATE TEMP TABLE sources_deepseek_usage_review (LIKE public.sources_deepseek_usage_review INCLUDING ALL) ON COMMIT DROP;
		INSERT INTO deepseek_usage_journal
		    (request_id,api_key_id,user_id,account_id,deadline,updated_at,state,revision,command,usage_log)
		SELECT 'ordered-fixture', n*16+slot,n,1,
		    CASE WHEN slot=0 AND n%2=0 THEN now()+interval '1 day' ELSE due END,
		    CASE WHEN slot=0 AND n%2=0 THEN due ELSE now()+interval '1 day' END,
		    CASE WHEN slot>1 THEN 'settled' WHEN slot=0 AND n%2=0 THEN 'ready' ELSE 'pending' END,
		    CASE WHEN slot=0 THEN 1 ELSE 0 END,
		    CASE WHEN slot=0 THEN '{}'::jsonb END, CASE WHEN slot=0 THEN '{}'::jsonb END
		FROM (SELECT n,now()-interval '1 day'+(n/4)*interval '1 second' AS due
		      FROM generate_series(1,4096) n) times CROSS JOIN generate_series(0,15) slot;

		INSERT INTO sources_deepseek_usage_review (event_id,revision,reason)
		SELECT `+deepSeekReviewEvent+`,revision,'fixture' FROM deepseek_usage_journal j
		WHERE state<>'settled' AND user_id%16=1;
		ANALYZE deepseek_usage_journal;
		ANALYZE sources_deepseek_usage_review;`)
	require.NoError(t, err)

	// LIKE chooses a fresh name for the copied expression index.
	var queueIndex string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT indexrelid::regclass::text FROM pg_index
		WHERE indrelid='pg_temp.deepseek_usage_journal'::regclass AND indexprs IS NOT NULL
		  AND indpred IS NOT NULL AND indnkeyatts=4`).Scan(&queueIndex))
	// Sparse holds can make a bulk anti-join followed by a sort look cheaper
	// than the ordered scan. Check both the first page and a real continuation.
	checkDeepSeekOrderedPages(t, tx, queueIndex, func(n int) bool { return n%16 == 1 })

	// A prefix longer than either page must not truncate results. Thereafter
	// allow absent, different-version, requested and due reviews.
	_, err = tx.ExecContext(ctx, `
		TRUNCATE pg_temp.sources_deepseek_usage_review;
		INSERT INTO sources_deepseek_usage_review (event_id,revision,reason,retry_at,recheck_requested)
		SELECT `+deepSeekReviewEvent+`,
		    CASE WHEN user_id>300 AND user_id%6=1 THEN revision+1 ELSE revision END, 'fixture',
		    CASE WHEN user_id>300 AND user_id%6=3 THEN now()
		         WHEN user_id>300 AND user_id%6=4 THEN now()+interval '1 hour' END,
		    user_id>300 AND user_id%6=2
		FROM deepseek_usage_journal j WHERE state<>'settled' AND (user_id<=300 OR user_id%6<>0);
		ANALYZE sources_deepseek_usage_review;`)
	require.NoError(t, err)
	checkDeepSeekOrderedPages(t, tx, queueIndex, func(n int) bool { return n <= 300 || n%6 >= 4 })
}

func checkDeepSeekOrderedPages(t *testing.T, tx *sql.Tx, queueIndex string, blocked func(int) bool) {
	t.Helper()
	ctx := t.Context()
	for slot, limit := range []int{32, 256} {
		q := service.DeepSeekUsageRecoveryQuery{Placeholders: slot == 1, Limit: limit}
		ordinal := 0
		for page := range 2 {
			query, args := deepSeekUsageRecoveryPageSQL(q)
			rows, err := tx.QueryContext(ctx, query, args...)
			require.NoError(t, err)
			start := ordinal
			var last service.DeepSeekUsageCursor
			for range limit {
				require.True(t, rows.Next())
				require.NoError(t, rows.Scan(&last.RequestID, &last.APIKeyID, &last.Revision, &last.DueAt, &last.Through))
				ordinal++
				for blocked(ordinal) {
					ordinal++
				}
				require.EqualValues(t, ordinal*16+slot, last.APIKeyID)
				require.Equal(t, 1-slot, last.Revision)
				if q.After != nil {
					require.True(t, last.Through.Equal(q.After.Through))
				}
			}
			require.False(t, rows.Next())
			require.NoError(t, rows.Err())
			require.NoError(t, rows.Close())

			var raw []byte
			require.NoError(t, tx.QueryRowContext(ctx, "EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF, FORMAT JSON) "+query, args...).Scan(&raw))
			checkDeepSeekOrderedPlan(t, raw, queueIndex, ordinal-start, page > 0)
			q.After = &last
		}
	}
}

func checkDeepSeekOrderedPlan(t *testing.T, raw []byte, index string, wantRead int, continuation bool) {
	t.Helper()
	type node struct {
		Kind   string `json:"Node Type"`
		Index  string `json:"Index Name"`
		Cond   string `json:"Index Cond"`
		Filter string
		Rows   float64 `json:"Actual Rows"` // PG 18 reports fractional per-loop averages.
		Loops  int     `json:"Actual Loops"`
		Plans  []node
	}
	var plan []struct{ Plan node }
	require.NoError(t, json.Unmarshal(raw, &plan))
	require.Len(t, plan, 1)
	var ordered, review bool
	stack := []node{plan[0].Plan}
	for len(stack) > 0 {
		n := stack[0]
		stack = append(stack[1:], n.Plans...)
		require.NotContains(t, n.Kind, "Sort")
		if n.Index == index {
			require.Equal(t, "Index Scan", n.Kind)
			require.Empty(t, n.Filter)
			require.Contains(t, n.Cond, "<=")
			require.Contains(t, n.Cond, "deadline")
			require.Contains(t, n.Cond, "updated_at")
			if continuation {
				require.Contains(t, n.Cond, ">")
				require.Contains(t, n.Cond, "request_id")
				require.Contains(t, n.Cond, "api_key_id")
			}
			require.Equal(t, 1, n.Loops)
			require.Equal(t, float64(wantRead), n.Rows, "stop once the page is full")
			ordered = true
		}
		if n.Index == "sources_deepseek_usage_review_pkey" && strings.Contains(n.Cond, "event_id = ") && n.Loops > 0 {
			review = true
		}
	}
	require.True(t, ordered, "expected ordered journal range")
	require.True(t, review, "expected a primary-key decision lookup")
}
