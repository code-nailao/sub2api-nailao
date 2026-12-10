//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestIngressRejectSamplesPostgresMergesOutOfOrderFlushes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	repo := &opsRepository{db: integrationDB}
	bucket := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	const ip = "192.0.2.85"
	const reason = "gateway_queue_full"
	row := func(first, last time.Duration, firstID, lastID string, count int64) *service.OpsIngressRejectAggregate {
		return &service.OpsIngressRejectAggregate{
			BucketStart: bucket, RejectReason: reason, RouteFamily: "messages", Protocol: "anthropic", ClientIP: ip,
			FirstSeen: bucket.Add(first), LastSeen: bucket.Add(last), FirstRequestID: firstID, LastRequestID: lastID,
			RequestCount: count,
		}
	}

	// Apply one aggregate per flush as if separate serving instances arrived
	// out of order. The IDs must follow the actual extrema, not upsert order.
	for _, item := range []*service.OpsIngressRejectAggregate{
		row(10*time.Second, 40*time.Second, "synthetic-middle", "synthetic-newest", 20),
		row(5*time.Second, 15*time.Second, "synthetic-oldest", "synthetic-older", 11),
		row(12*time.Second, 22*time.Second, "synthetic-overlap-first", "synthetic-overlap-last", 10),
	} {
		require.NoError(t, repo.BatchUpsertIngressRejects(ctx, []*service.OpsIngressRejectAggregate{item}))
	}
	list, err := repo.ListIngressRejects(ctx, &service.OpsIngressRejectFilter{RejectReason: reason, ClientIP: ip})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	got := list.Items[0]
	require.EqualValues(t, 41, got.RequestCount)
	require.True(t, got.FirstSeen.Equal(bucket.Add(5*time.Second)))
	require.True(t, got.LastSeen.Equal(bucket.Add(40*time.Second)))
	require.Equal(t, "synthetic-oldest", got.FirstRequestID)
	require.Equal(t, "synthetic-newest", got.LastRequestID)

	// An older binary can still insert an ordinary ingress row without samples.
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO ops_ingress_reject_aggregates
		(bucket_start, reject_reason, route_family, protocol, client_ip, request_count, first_seen, last_seen)
		VALUES ($1, 'invalid_api_key', 'messages', 'anthropic', $2, 1, $1, $1)`, bucket, ip)
	require.NoError(t, err)
	old, err := repo.ListIngressRejects(ctx, &service.OpsIngressRejectFilter{RejectReason: "invalid_api_key", ClientIP: ip})
	require.NoError(t, err)
	require.Len(t, old.Items, 1)
	require.Empty(t, old.Items[0].FirstRequestID)
	require.Empty(t, old.Items[0].LastRequestID)
}
