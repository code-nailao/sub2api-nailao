//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type sourcesDashboardRefreshStub struct {
	*dashboardAggregationRollupRepoTestStub
	at     time.Time
	called bool
	budget time.Duration
}

func (s *sourcesDashboardRefreshStub) RefreshSourcesUserDashboard(ctx context.Context, now time.Time) error {
	s.called = true
	s.at = now
	deadline, _ := ctx.Deadline()
	s.budget = time.Until(deadline)
	return errors.New("deferred background refresh")
}

func TestSourcesDashboardRefreshUsesExistingSlot(t *testing.T) {
	base := &dashboardAggregationRepoTestStub{watermark: time.Now().UTC()}
	repo := &sourcesDashboardRefreshStub{dashboardAggregationRollupRepoTestStub: &dashboardAggregationRollupRepoTestStub{dashboardAggregationRepoTestStub: base}}
	s := &DashboardAggregationService{repo: repo, running: 1}
	s.runScheduledAggregation()
	require.False(t, repo.called)
	s.running = 0
	s.runScheduledAggregation()
	require.True(t, repo.called)
	require.Equal(t, base.lastEnd, repo.at)
	require.Positive(t, repo.budget)
	require.LessOrEqual(t, repo.budget, 20*time.Second)
	require.Equal(t, 1, repo.groupRollupCalls)
	require.Zero(t, s.running)
}
