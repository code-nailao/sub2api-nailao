package repository

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

const (
	maxAPIKeyDashboardReads = 8
	apiKeyDashboardTimeout  = 10 * time.Second
	apiKeyDashboardRateSpan = 5 * time.Minute
)

var errAPIKeyDashboardBusy = errors.New("API key usage summary is busy")

// GetAPIKeyDashboardStats reads the gateway summary for an already-authorized key.
func (r *usageLogRepository) GetAPIKeyDashboardStats(ctx context.Context, apiKeyID int64) (*UserDashboardStats, error) {
	now := timezone.Now()
	// Gateway authentication binds this identity on every request. An internal
	// caller without that identity can read independently but cannot join a flight.
	viewerID, _ := ctx.Value(ctxkey.UserID).(int64)
	scope := apiKeyDashboardScope{viewerID: viewerID, apiKeyID: apiKeyID, dayStart: timezone.StartOfDay(now).UTC()}
	return r.keyDashboard.read(ctx, scope, func(queryCtx context.Context) (*UserDashboardStats, error) {
		return r.queryAPIKeyDashboardStats(queryCtx, apiKeyID, scope.dayStart, now.Add(-apiKeyDashboardRateSpan))
	})
}

type apiKeyDashboardScope struct {
	viewerID int64
	apiKeyID int64
	dayStart time.Time
}

type apiKeyDashboardReads struct {
	mu      sync.Mutex
	pending map[apiKeyDashboardScope]*apiKeyDashboardRead
	running int // Includes canceled reads until the query actually returns.
}

type apiKeyDashboardRead struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	waiters int
	stats   *UserDashboardStats
	err     error
}

type apiKeyDashboardQuery func(context.Context) (*UserDashboardStats, error)

func (r *apiKeyDashboardReads) read(ctx context.Context, scope apiKeyDashboardScope, query apiKeyDashboardQuery) (*UserDashboardStats, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	call := r.pending[scope]
	if call == nil {
		if r.running >= maxAPIKeyDashboardReads {
			r.mu.Unlock()
			return nil, errAPIKeyDashboardBusy
		}
		queryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), apiKeyDashboardTimeout)
		call = &apiKeyDashboardRead{ctx: queryCtx, cancel: cancel, done: make(chan struct{})}
		if scope.viewerID > 0 && scope.apiKeyID > 0 {
			if r.pending == nil {
				r.pending = make(map[apiKeyDashboardScope]*apiKeyDashboardRead)
			}
			r.pending[scope] = call
		}
		r.running++
		go r.run(scope, call, query)
	} else if err := call.ctx.Err(); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	call.waiters++
	r.mu.Unlock()

	select {
	case <-ctx.Done():
		r.mu.Lock()
		call.waiters--
		if call.waiters == 0 {
			call.cancel()
		}
		r.mu.Unlock()
		return nil, ctx.Err()
	case <-call.done:
	case <-call.ctx.Done():
		// A finished read also cancels its timer. Prefer a published result.
		select {
		case <-call.done:
		default:
			return nil, call.ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if call.err != nil || call.stats == nil {
		return nil, call.err
	}
	stats := *call.stats
	stats.ByPlatform = slices.Clone(stats.ByPlatform)
	return &stats, nil
}

func (r *apiKeyDashboardReads) run(scope apiKeyDashboardScope, call *apiKeyDashboardRead, query apiKeyDashboardQuery) {
	defer call.cancel()
	defer func() {
		if recover() != nil {
			call.stats, call.err = nil, errors.New("API key usage summary failed")
		}
		r.mu.Lock()
		if r.pending[scope] == call {
			delete(r.pending, scope)
		}
		r.running--
		close(call.done)
		r.mu.Unlock()
	}()
	call.stats, call.err = query(call.ctx)
	if err := call.ctx.Err(); err != nil {
		call.stats, call.err = nil, err
	}
}

// Read the lifetime and two windows in the same snapshot. Restrict the
// window aggregates to the time index range so old rows only feed the
// lifetime scan. Cleanup aggregates cannot stand in for per-key detail.
const apiKeyDashboardSQL = `
	SELECT lifetime.*, windows.*
	FROM (
		SELECT
			COUNT(*),
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(total_cost), 0),
			COALESCE(SUM(actual_cost), 0),
			COALESCE(AVG(duration_ms), 0)
		FROM usage_logs WHERE api_key_id = $1
	) AS lifetime
	CROSS JOIN (
		SELECT
			COUNT(*) FILTER (WHERE created_at >= $2),
			COALESCE(SUM(input_tokens) FILTER (WHERE created_at >= $2), 0),
			COALESCE(SUM(output_tokens) FILTER (WHERE created_at >= $2), 0),
			COALESCE(SUM(cache_creation_tokens) FILTER (WHERE created_at >= $2), 0),
			COALESCE(SUM(cache_read_tokens) FILTER (WHERE created_at >= $2), 0),
			COALESCE(SUM(total_cost) FILTER (WHERE created_at >= $2), 0),
			COALESCE(SUM(actual_cost) FILTER (WHERE created_at >= $2), 0),
			COUNT(*) FILTER (WHERE created_at >= $3),
			COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens) FILTER (WHERE created_at >= $3), 0)
		FROM usage_logs WHERE api_key_id = $1 AND created_at >= LEAST($2::timestamptz, $3::timestamptz)
	) AS windows
`

func (r *usageLogRepository) queryAPIKeyDashboardStats(ctx context.Context, apiKeyID int64, dayStart, recentStart time.Time) (*UserDashboardStats, error) {
	stats := &UserDashboardStats{TotalAPIKeys: 1, ActiveAPIKeys: 1}
	var recentRequests, recentTokens int64
	if err := scanSingleRow(ctx, r.sql, apiKeyDashboardSQL, []any{apiKeyID, dayStart, recentStart},
		&stats.TotalRequests, &stats.TotalInputTokens, &stats.TotalOutputTokens,
		&stats.TotalCacheCreationTokens, &stats.TotalCacheReadTokens,
		&stats.TotalCost, &stats.TotalActualCost, &stats.AverageDurationMs,
		&stats.TodayRequests, &stats.TodayInputTokens, &stats.TodayOutputTokens,
		&stats.TodayCacheCreationTokens, &stats.TodayCacheReadTokens,
		&stats.TodayCost, &stats.TodayActualCost, &recentRequests, &recentTokens,
	); err != nil {
		return nil, err
	}
	stats.TotalTokens = stats.TotalInputTokens + stats.TotalOutputTokens + stats.TotalCacheCreationTokens + stats.TotalCacheReadTokens
	stats.TodayTokens = stats.TodayInputTokens + stats.TodayOutputTokens + stats.TodayCacheCreationTokens + stats.TodayCacheReadTokens
	minutes := int64(apiKeyDashboardRateSpan / time.Minute)
	stats.Rpm, stats.Tpm = recentRequests/minutes, recentTokens/minutes
	return stats, nil
}
