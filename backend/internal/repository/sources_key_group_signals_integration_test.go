//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestKeyGroupRateChangesCommittedValuesAndViewer(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	repo := newGroupRepositoryWithSQL(tx.Client(), tx)
	viewer := mustCreateUser(t, tx.Client(), &service.User{})
	other := mustCreateUser(t, tx.Client(), &service.User{})
	first, err := tx.Client().Group.Create().SetName("rate-events-first").SetRateMultiplier(0.1234).Save(ctx)
	require.NoError(t, err)
	second, err := tx.Client().Group.Create().SetName("rate-events-second").Save(ctx)
	require.NoError(t, err)
	ids := []int64{first.ID, second.ID}
	read := func(uid int64, visible []int64) map[int64]service.GroupRateChange {
		t.Helper()
		records, err := repo.LatestGroupRateChanges(ctx, uid, visible, time.Time{})
		require.NoError(t, err)
		return records
	}
	run := func(q string, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	require.Empty(t, read(viewer.ID, ids))
	// Full group saves write rate_multiplier even for unrelated field edits.
	item, err := repo.GetByIDLite(ctx, first.ID)
	require.NoError(t, err)
	item.Description = "unchanged rate"
	item.PeakRateMultiplier = 1.25
	item.ImageRateMultiplier = 1.5
	require.NoError(t, repo.Update(ctx, item))
	run("UPDATE groups SET rate_multiplier = 0.123401 WHERE id = $1", first.ID)
	require.Empty(t, read(viewer.ID, ids))
	item.RateMultiplier = 0.1233
	require.NoError(t, repo.Update(ctx, item))
	original := read(viewer.ID, ids)
	require.Len(t, original, 1)
	require.Equal(t, 0.1234, original[first.ID].PreviousRate)
	require.Equal(t, 0.1233, original[first.ID].CurrentRate)
	require.False(t, original[first.ID].ChangedAt.IsZero())
	run("SAVEPOINT tentative_rate")
	run("UPDATE groups SET rate_multiplier = 0 WHERE id = $1", first.ID)
	tentative := read(viewer.ID, ids)
	require.Contains(t, tentative, first.ID)
	require.Equal(t, 0.1233, tentative[first.ID].PreviousRate)
	require.Zero(t, tentative[first.ID].CurrentRate)
	// Ignore an out-of-window latest event, not fall back to an older
	// matching row if clocks move backwards.
	run(`UPDATE sources_group_rate_changes SET changed_at=$1
        WHERE id=(SELECT MAX(id) FROM sources_group_rate_changes WHERE group_id=$2)`,
		original[first.ID].ChangedAt.Add(-time.Hour), first.ID)
	outdated, err := repo.LatestGroupRateChanges(ctx, viewer.ID, ids, original[first.ID].ChangedAt.Add(-time.Minute))
	require.NoError(t, err)
	require.Empty(t, outdated)
	run("ROLLBACK TO SAVEPOINT tentative_rate")
	require.Equal(t, original, read(viewer.ID, ids))
	run("UPDATE groups SET rate_multiplier = 0.7 WHERE id = $1", second.ID)
	require.Len(t, read(viewer.ID, ids), 2)
	require.Equal(t, original, read(viewer.ID, ids[:1]))
	require.Empty(t, read(viewer.ID, nil))
	require.Empty(t, read(0, ids))
	for _, rate := range []float64{0, 0.1233, 0.75} {
		run(`INSERT INTO user_group_rate_multipliers (user_id,group_id,rate_multiplier)
            VALUES ($1,$2,$3) ON CONFLICT (user_id,group_id) DO UPDATE SET rate_multiplier = EXCLUDED.rate_multiplier`, viewer.ID, first.ID, rate)
		changes := read(viewer.ID, ids)
		require.Len(t, changes, 1)
		require.Contains(t, changes, second.ID)
		require.Equal(t, original, read(other.ID, ids[:1]))
	}
	run("UPDATE user_group_rate_multipliers SET rate_multiplier=NULL, rpm_override=7 WHERE user_id=$1 AND group_id=$2", viewer.ID, first.ID)
	require.Equal(t, original, read(viewer.ID, ids[:1]), "an RPM-only override still uses the base rate")
	filtered, err := repo.LatestGroupRateChanges(ctx, viewer.ID, ids[:1], original[first.ID].ChangedAt)
	require.NoError(t, err)
	require.Empty(t, filtered)
}

func TestKeyGroupRateChangesMigrationAndDeletion(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	var id int64
	require.NoError(t, tx.QueryRowContext(ctx, "INSERT INTO groups (name) VALUES ('rate-events-legacy') RETURNING id").Scan(&id))
	sql, err := migrations.FS.ReadFile("305_sources_group_rate_changes.sql")
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(sql))
	require.NoError(t, err)
	count := func(expected int) {
		t.Helper()
		var got int
		require.NoError(t, tx.QueryRowContext(ctx, "SELECT count(*) FROM sources_group_rate_changes WHERE group_id=$1", id).Scan(&got))
		require.Equal(t, expected, got)
	}
	count(0)
	_, err = tx.ExecContext(ctx, "UPDATE groups SET rate_multiplier = 0.75 WHERE id=$1", id)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, "UPDATE groups SET rate_multiplier = 0.75 WHERE id=$1", id)
	require.NoError(t, err)
	count(1)
	_, err = tx.ExecContext(ctx, "UPDATE groups SET rate_multiplier = 0.5, deleted_at = NOW() WHERE id=$1", id)
	require.NoError(t, err)
	count(1)
	_, err = tx.ExecContext(ctx, "DELETE FROM groups WHERE id=$1", id)
	require.NoError(t, err)
	count(0)
}

func TestKeyGroupRateChangesSerializeConcurrentEdits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var id int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO groups (name,rate_multiplier)
        VALUES ($1,1) RETURNING id`, fmt.Sprintf("rate-events-race-%d", time.Now().UnixNano())).Scan(&id))
	t.Cleanup(func() { _, _ = integrationDB.Exec("DELETE FROM groups WHERE id=$1", id) })
	// The waiting transaction starts first, but updates the row second.
	waiter := testTx(t)
	var pid int
	require.NoError(t, waiter.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid))
	writer := testTx(t)
	_, err := writer.ExecContext(ctx, "UPDATE groups SET rate_multiplier=0.5 WHERE id=$1", id)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := waiter.ExecContext(ctx, "UPDATE groups SET rate_multiplier=0.25 WHERE id=$1", id)
		done <- err
	}()
	require.Eventually(t, func() bool {
		var blocked bool
		return integrationDB.QueryRowContext(ctx, "SELECT cardinality(pg_blocking_pids($1)) > 0", pid).Scan(&blocked) == nil && blocked
	}, 5*time.Second, 20*time.Millisecond)
	read := func() map[int64]service.GroupRateChange {
		t.Helper()
		events, err := newGroupRepositoryWithSQL(nil, integrationDB).LatestGroupRateChanges(ctx, 1, []int64{id}, time.Time{})
		require.NoError(t, err)
		return events
	}
	require.Empty(t, read(), "the uncommitted change must be invisible")
	require.NoError(t, writer.Commit())
	require.NoError(t, <-done)
	require.Equal(t, 0.5, read()[id].CurrentRate)
	require.NoError(t, waiter.Commit())
	latest := read()[id]
	require.Equal(t, 0.5, latest.PreviousRate)
	require.Equal(t, 0.25, latest.CurrentRate)
	var count int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT count(*) FROM sources_group_rate_changes WHERE group_id=$1", id).Scan(&count))
	require.Equal(t, 2, count)
}
