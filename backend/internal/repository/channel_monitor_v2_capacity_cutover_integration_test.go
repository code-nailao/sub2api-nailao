//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2CapacityCutoverPostgres(t *testing.T) {
	ctx := t.Context()
	db := setupChannelMonitorV2CapacityCutoverDB(t)
	monitor := NewChannelMonitorV2Repository(db)
	ops := NewOpsRepository(db).(*opsRepository)

	const platform, model = "openai", "fixture-model"
	const group, account = int64(1), int64(1)
	_, err := db.ExecContext(ctx, `INSERT INTO groups (id, name, platform) VALUES ($1, 'fixture', $2)`, group, platform)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO accounts (id, name, platform, type) VALUES ($1, 'fixture', $2, 'apikey')`, account, platform)
	require.NoError(t, err)

	bucket := 5 * time.Minute
	start := time.Now().UTC().Truncate(time.Hour).Add(-50 * time.Minute)
	cutover, end := start.Add(bucket), start.Add(2*bucket)
	queue, limit := service.IngressRejectGatewayQueueFull, service.IngressRejectGatewayConcurrencyLimit

	for i, at := range []time.Time{start, cutover} {
		for n := range 6 {
			_, err = db.ExecContext(ctx, `INSERT INTO usage_logs
				(id, user_id, api_key_id, account_id, group_id, request_id, model, requested_model, input_tokens, actual_cost, created_at)
				VALUES ($1, 1, 1, $2, $3, $4, $5, $5, 20, 1, $6)`, i*10+n+1, account, group, fmt.Sprintf("fixture-success-%d-%d", i, n), model, at.Add(time.Second))
			require.NoError(t, err)
		}
		insertError := func(id int, owner, category string, status int, upstream, groupID, modelName any) {
			t.Helper()
			_, err := db.ExecContext(ctx, `INSERT INTO ops_error_logs
				(id, request_id, platform, group_id, model, requested_model, error_phase, error_type, error_owner, status_code, upstream_status_code, created_at)
				VALUES ($1, $2, $3, $4, $5, $5, 'request', $6, $7, $8, $9, $10)`, i*10+id, fmt.Sprintf("fixture-error-%d-%d", i, id), platform, groupID, modelName, category, owner, status, upstream, at.Add(2*time.Second))
			require.NoError(t, err)
		}
		insertError(1, "provider", "rate_limit_error", 429, 429, group, model)
		insertError(2, "provider", "api_error", 502, 502, group, model)
		if i == 0 {
			// Legacy representation of the same locally rejected traffic. Both
			// attempts have a known platform, but only one has group/model attribution.
			insertError(3, "system", "rate_limit_error", 429, nil, group, model)
			insertError(4, "system", "rate_limit_error", 429, nil, nil, nil)
			continue
		}
		// The new ingress store has no group or model columns. Model the
		// persisted batch, leaving the provider 429/502 in ops_error_logs.
		require.NoError(t, ops.BatchUpsertIngressRejects(ctx, []*service.OpsIngressRejectAggregate{
			{BucketStart: at, RejectReason: queue, RouteFamily: "responses", Protocol: "openai", ClientIP: "192.0.2.210", RequestCount: 1, FirstSeen: at, LastSeen: at},
			{BucketStart: at, RejectReason: limit, RouteFamily: "responses", Protocol: "openai", ClientIP: "192.0.2.210", RequestCount: 1, FirstSeen: at, LastSeen: at},
		}))
	}

	require.NoError(t, monitor.RecomputeRange(ctx, start, end))
	type expected struct {
		successes, failures, capacity, serverErrors, upstream int64
		rpm, apiSuccessRate                                   float64
		availability, availabilityIgnoringCapacity            float64
	}
	for _, tc := range []struct {
		name          string
		from, through time.Time
		groupIDs      []int64
		models        []string
		want          expected
	}{
		{"legacy all", start, cutover, nil, nil, expected{6, 4, 3, 1, 2, 2, 0.6, 0.6, 0.9}},
		{"legacy group and model", start, cutover, []int64{group}, []string{model}, expected{6, 3, 2, 1, 2, 1.8, 6.0 / 9, 6.0 / 9, 8.0 / 9}},
		{"aggregated all", cutover, end, nil, nil, expected{6, 2, 1, 1, 2, 1.6, 0.75, 0.75, 0.875}},
		{"aggregated group and model", cutover, end, []int64{group}, []string{model}, expected{6, 2, 1, 1, 2, 1.6, 0.75, 0.75, 0.875}},
		{"mixed history", start, end, nil, nil, expected{12, 6, 4, 2, 4, 1.8, 12.0 / 18, 12.0 / 18, 16.0 / 18}},
	} {
		for _, policy := range []struct {
			name               string
			ignored            []string
			wantUIAvailability float64
		}{
			{"capacity counted", nil, tc.want.availability},
			{"capacity ignored", []string{"rate_or_capacity"}, tc.want.availabilityIgnoringCapacity},
		} {
			t.Run(tc.name+"/"+policy.name, func(t *testing.T) {
				cfg := service.ChannelMonitorV2Config{
					Platforms:              []service.ChannelMonitorV2PlatformConfig{{Platform: platform, Enabled: true}},
					IgnoredErrorCategories: policy.ignored,
				}
				filter := service.ChannelMonitorV2Filter{Start: tc.from, End: tc.through, Bucket: bucket, GroupIDs: tc.groupIDs, Models: tc.models}
				snap, err := monitor.GetSnapshot(ctx, filter, cfg, true)
				require.NoError(t, err)
				metric := snap.Metrics
				require.Equal(t, tc.want.successes, metric.SuccessRequests)
				require.Equal(t, tc.want.failures, metric.ErrorRequests)
				require.Equal(t, tc.want.successes+tc.want.failures, metric.RequestCount)
				require.InDelta(t, tc.want.rpm, metric.RPM, 1e-9)
				// The API keeps success/request. The UI instead shows 1-error_rate:
				// an ignored error stays in the denominator until it leaves V2.
				require.InDelta(t, tc.want.apiSuccessRate, metric.SuccessRate, 1e-9, "API success rate")
				require.InDelta(t, policy.wantUIAvailability, 1-metric.ErrorRate, 1e-9, "UI availability")
				require.NotNil(t, metric.UpstreamAffectedRequests)
				require.Equal(t, tc.want.upstream, *metric.UpstreamAffectedRequests)

				report, err := monitor.GetErrors(ctx, filter, cfg, false)
				require.NoError(t, err)
				byCategory := make(map[string]int64)
				for _, row := range report.Items {
					byCategory[row.Category] = row.Count
					require.Equal(t, row.Category == "rate_or_capacity" && len(policy.ignored) > 0, row.Ignored)
				}
				require.Equal(t, map[string]int64{"rate_or_capacity": tc.want.capacity, "upstream_5xx": tc.want.serverErrors}, byCategory)
			})
		}
	}

	for _, tc := range []struct {
		name          string
		from, through time.Time
		wantPerReason int64
	}{
		{"legacy", start, cutover, 0},
		{"aggregated", cutover, end, 1},
	} {
		t.Run("site-wide "+tc.name, func(t *testing.T) {
			summary, err := ops.SummarizeGatewayCapacityRejects(ctx, tc.from, tc.through)
			require.NoError(t, err)
			require.Equal(t, tc.wantPerReason, summary.QueueFullCount)
			require.Equal(t, tc.wantPerReason, summary.ConcurrencyLimitCount)
		})
	}
}

func setupChannelMonitorV2CapacityCutoverDB(t *testing.T) *sql.DB {
	t.Helper()
	const schema = "monitor_v2_capacity_cutover"
	_, err := integrationDB.ExecContext(t.Context(), "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	})
	dsn, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("postgres", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	// Reuse the real migrated schemas without rewriting the fixture database's
	// shared watermark or facts. Explicit IDs avoid reuse of serial defaults.
	for _, table := range []string{
		"groups", "accounts", "usage_logs", "ops_error_logs", "ops_ingress_reject_aggregates",
		"channel_monitor_v2_watermarks", "channel_monitor_v2_metrics_1m", "channel_monitor_v2_metrics_rollup",
		"channel_monitor_v2_latency_histograms_1m", "channel_monitor_v2_latency_histograms_rollup",
		"channel_monitor_v2_error_metrics_1m", "channel_monitor_v2_error_metrics_rollup",
		"channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_user_metrics_rollup",
	} {
		_, err := db.ExecContext(t.Context(), "CREATE TABLE "+table+" (LIKE public."+table+" INCLUDING ALL)")
		require.NoError(t, err)
	}
	// The real ingress writer supplies no ID. Give this private fixture a local
	// sequence rather than using the copied default from the public schema.
	_, err = db.ExecContext(t.Context(), `ALTER TABLE ops_ingress_reject_aggregates ALTER COLUMN id DROP DEFAULT;
		ALTER TABLE ops_ingress_reject_aggregates ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY`)
	require.NoError(t, err)
	return db
}
