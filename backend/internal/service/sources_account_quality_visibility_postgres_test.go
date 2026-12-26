//go:build integration

package service

import (
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestAccountQualityVisibilityPostgres(t *testing.T) {
	ctx, db := t.Context(), imageBufferPostgres(t)
	exec := func(query string) {
		t.Helper()
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err)
	}
	schema, err := migrations.FS.ReadFile("001_init.sql")
	require.NoError(t, err)
	exec(string(schema))
	groups, err := migrations.FS.ReadFile("003_subscription.sql")
	require.NoError(t, err)
	exec(string(groups))
	migration, err := migrations.FS.ReadFile("310_sources_account_quality_visibility.sql")
	require.NoError(t, err)
	exec(string(migration))
	// No probe tables, scheduler, account repository or transport are needed.
	s := &AccountQualityService{db: db}
	all := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9}
	exec(`INSERT INTO accounts(name,platform,type) SELECT 'fixture','openai','apikey' FROM generate_series(1,9);
		INSERT INTO groups(name,platform) SELECT 'group-' || n,'openai' FROM generate_series(1,5) AS n;
		INSERT INTO groups(name,platform) VALUES('other','anthropic');
		UPDATE groups SET status='inactive' WHERE id=4;
		UPDATE groups SET deleted_at=now() WHERE id=5;
		UPDATE accounts SET deleted_at=now() WHERE id=8;
		INSERT INTO account_groups(account_id,group_id) VALUES
			(1,1),(2,1),(2,2),(3,1),(3,3),(4,2),(4,4),(4,5),(5,4),(5,5),(7,3),(8,1),(9,2),(9,3)`)
	initial, err := s.Visibility(ctx)
	require.NoError(t, err)
	require.Equal(t, &AccountQualityVisibility{ProbeExcludedGroupIDs: []int64{}, MetricsExcludedGroupIDs: []int64{}}, initial)
	none, err := ReadAccountQualityExclusions(ctx, db, nil)
	require.NoError(t, err)
	require.Empty(t, none)
	hidden, err := ReadAccountQualityExclusions(ctx, db, all)
	require.NoError(t, err)
	require.Empty(t, hidden)
	for _, id := range []int64{4, 5, 6, 999} {
		in := *initial
		in.ProbeExcludedGroupIDs = []int64{id}
		_, err := s.SaveVisibility(ctx, in)
		require.ErrorIs(t, err, errQualityVisibilityInvalid)
	}
	in := AccountQualityVisibility{ProbeExcludedGroupIDs: []int64{2, 1}, MetricsExcludedGroupIDs: []int64{1, 3}}
	saved, err := s.SaveVisibility(ctx, in)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	require.Equal(t, []int64{1, 2}, saved.ProbeExcludedGroupIDs)
	exec(string(migration))
	exec(`UPDATE groups SET name='renamed-fixture' WHERE id=1`)
	stored, err := (&AccountQualityService{db: db}).Visibility(ctx)
	require.NoError(t, err)
	require.Equal(t, saved, stored)
	hidden, err = ReadAccountQualityExclusions(ctx, db, all)
	require.NoError(t, err)
	// 9 belongs to one probe-only and one metrics-only group. The union
	// covers both groups, but neither column alone does.
	require.Equal(t, map[int64]AccountQualityExclusion{
		1: {ProbeHidden: true, MetricsHidden: true},
		2: {ProbeHidden: true},
		3: {MetricsHidden: true},
		4: {ProbeHidden: true},
		7: {MetricsHidden: true},
	}, hidden)

	t.Run("metrics recheck every membership before using warm entries without probe tables", func(t *testing.T) {
		now := time.Now().UTC()
		svc := &AccountQualityService{db: db}
		cache := &svc.metricCache
		cache.entries = make(map[qualityMetricKey]qualityMetricsEntry)
		for _, id := range append(all, 11, 12, 13) {
			cache.entries[qualityMetricKey{id, 24}] = qualityMetricsEntry{snapshot: &qualityMetricSnapshot{AsOf: now}, status: "ok", nextRead: now.Add(qualityMetricFresh)}
		}
		_, err := db.ExecContext(ctx, `INSERT INTO accounts(name,platform,type) VALUES ('other','anthropic','apikey');
            INSERT INTO accounts(name,platform,type) SELECT 'warm','openai','apikey' FROM generate_series(1,3)`)
		require.NoError(t, err)
		batch, err := svc.MetricsBatch(ctx, append(all, 6, 10, 999, 11, 12, 13))
		require.NoError(t, err)
		require.Len(t, batch.Rows, 11)
		require.False(t, batch.MetricsUnavailable)
		for _, id := range []int64{1, 2, 3, 4, 5, 6, 7, 9, 11, 12, 13} {
			row, ok := batch.Rows[id]
			require.True(t, ok)
			require.Equal(t, hidden[id].MetricsHidden, row.MetricsHidden)
			if row.MetricsHidden {
				require.Nil(t, row.Metrics)
				require.Empty(t, row.MetricsStatus)
			} else {
				require.NotNil(t, row.Metrics)
				require.Equal(t, "ok", row.MetricsStatus)
			}
		}
		_, err = db.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id) VALUES(11,1);
              UPDATE accounts SET deleted_at=now() WHERE id=12;
              UPDATE accounts SET platform='anthropic' WHERE id=13`)
		require.NoError(t, err)
		next, err := svc.MetricsBatch(ctx, []int64{11, 12, 13})
		require.NoError(t, err)
		require.Equal(t, map[int64]accountMetricsRow{11: {MetricsHidden: true}}, next.Rows)
	})

	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	only, err := ReadAccountQualityExclusions(ctx, tx, []int64{2, 2, 6})
	require.NoError(t, err)
	require.Equal(t, map[int64]AccountQualityExclusion{2: {ProbeHidden: true}}, only)
	// A plan writer holds a shared lock through commit. A concurrent edit
	// cannot slip between the eligibility check and insertion of the plan.
	_, err = db.ExecContext(ctx, "SELECT revision FROM sources_account_quality_visibility FOR UPDATE NOWAIT")
	var lockErr *pq.Error
	require.ErrorAs(t, err, &lockErr)
	require.Equal(t, pq.ErrorCode("55P03"), lockErr.Code)
	require.NoError(t, tx.Commit())

	// Newly inactive references stay editable, but are never counted as
	// effective memberships or copied into another exclusion set.
	exec(`UPDATE groups SET status='inactive' WHERE id=2`)
	hidden, err = ReadAccountQualityExclusions(ctx, db, []int64{2, 4})
	require.NoError(t, err)
	require.Equal(t, map[int64]AccountQualityExclusion{2: {ProbeHidden: true, MetricsHidden: true}}, hidden)
	in = *saved
	in.MetricsExcludedGroupIDs = []int64{2}
	_, err = s.SaveVisibility(ctx, in)
	require.ErrorIs(t, err, errQualityVisibilityInvalid)
	in.MetricsExcludedGroupIDs = []int64{}
	saved, err = s.SaveVisibility(ctx, in)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, saved.ProbeExcludedGroupIDs)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var errs [2]error
	for i := range errs {
		wg.Go(func() {
			edit := *saved
			edit.ProbeExcludedGroupIDs = []int64{}
			edit.MetricsExcludedGroupIDs = []int64{int64(1 + 2*i)}
			<-start
			_, errs[i] = s.SaveVisibility(ctx, edit)
		})
	}
	close(start)
	wg.Wait()
	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	require.NoError(t, errs[winner])
	require.ErrorIs(t, errs[1-winner], errProbeConflict)
	stored, err = s.Visibility(ctx)
	require.NoError(t, err)
	require.Equal(t, saved.Revision+1, stored.Revision)
	require.Empty(t, stored.ProbeExcludedGroupIDs)
	require.Equal(t, []int64{int64(1 + 2*winner)}, stored.MetricsExcludedGroupIDs)
}
