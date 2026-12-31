package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Hold the first physical preparations until every cold reader has started.
// A DB statement may later prepare on additional connections, so count the
// initial contenders separately from the driver's per-connection statements.
type labelTestConnector struct {
	started        chan *labelTestStmt
	release        chan struct{}
	opened, closed atomic.Int32
	finishOnCancel bool
}

func (p *labelTestConnector) Driver() driver.Driver { return timingFakeDriver{} }
func (p *labelTestConnector) Connect(context.Context) (driver.Conn, error) {
	return &labelTestConn{probe: p}, nil
}

type labelTestConn struct {
	timingFakeConn
	probe *labelTestConnector
}

func (c *labelTestConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	p := c.probe
	stmt := &labelTestStmt{probe: p, query: query}
	if n := p.opened.Add(1); int(n) <= cap(p.started) {
		p.started <- stmt
		select {
		case <-ctx.Done():
			if !p.finishOnCancel {
				p.opened.Add(-1)
				return nil, ctx.Err()
			}
		case <-p.release:
		}
	}
	return stmt, nil
}

type labelTestStmt struct {
	timingFakeStmt
	probe  *labelTestConnector
	query  string
	closed atomic.Bool
}

func (s *labelTestStmt) Close() error {
	s.closed.Store(true)
	s.probe.closed.Add(1)
	return nil
}

func labelTestPool(t *testing.T, n int) (*usageLogRepository, *labelTestConnector) {
	t.Helper()
	probe := &labelTestConnector{started: make(chan *labelTestStmt, n), release: make(chan struct{})}
	db := sql.OpenDB(probe)
	db.SetMaxOpenConns(n)
	db.SetMaxIdleConns(n)
	t.Cleanup(func() { _ = db.Close() })
	return newUsageLogRepositoryWithSQL(nil, db), probe
}

func queryTestLabels(ctx context.Context, r *usageLogRepository, admin bool) error {
	rows, err := r.queryUsageListLabels(ctx, admin)
	if err != nil {
		return err
	}
	return rows.Close()
}

func TestUsageListLabelsConcurrentFirstUse(t *testing.T) {
	const readers = 8
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	repo, p := labelTestPool(t, readers)
	results := make(chan error, readers)
	for i := range readers {
		go func() { results <- queryTestLabels(ctx, repo, i%2 == 0) }()
	}
	var first []*labelTestStmt
	for range readers {
		select {
		case stmt := <-p.started:
			first = append(first, stmt)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(p.release)
	for range readers {
		require.NoError(t, <-results)
	}
	retained := map[string]int{}
	for _, stmt := range first {
		if !stmt.closed.Load() {
			retained[stmt.query]++
		}
	}
	require.Equal(t, map[string]int{adminUsageListLabelsSQL: 1, personalUsageListLabelsSQL: 1}, retained)
	require.NotSame(t, repo.listLabels.admin.Load(), repo.listLabels.personal.Load())
	require.NoError(t, repo.db.Close())
	require.Equal(t, p.opened.Load(), p.closed.Load())
	require.Error(t, queryTestLabels(ctx, repo, true))
}

func TestUsageListLabelsCancelFirstUse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		finish bool
	}{
		{"driver cancels", false}, {"driver finishes after cancellation", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, p := labelTestPool(t, 1)
			p.finishOnCancel = tc.finish
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			first, stop := context.WithCancel(ctx)
			defer stop()
			done := make(chan error, 1)
			go func() { done <- queryTestLabels(first, repo, false) }()
			select {
			case <-p.started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			stop()
			require.ErrorIs(t, <-done, context.Canceled)
			require.Nil(t, repo.listLabels.personal.Load())
			require.Equal(t, p.opened.Load(), p.closed.Load())
			close(p.release)
			require.NoError(t, queryTestLabels(ctx, repo, false))
			require.NotNil(t, repo.listLabels.personal.Load())
			require.Nil(t, repo.listLabels.admin.Load())
			require.NoError(t, repo.db.Close())
			require.Equal(t, p.opened.Load(), p.closed.Load())
		})
	}
}

func TestUsageListLabelsCloseDuringPrepare(t *testing.T) {
	repo, p := labelTestPool(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- queryTestLabels(ctx, repo, true) }()
	select {
	case <-p.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// Pool shutdown must not wait for this blocked driver call.
	shutdown := make(chan error, 1)
	go func() { shutdown <- repo.db.Close() }()
	select {
	case err := <-shutdown:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(p.release)
	require.Error(t, <-done)
	require.Equal(t, int32(1), p.closed.Load())
	require.Error(t, queryTestLabels(ctx, repo, true))
}
