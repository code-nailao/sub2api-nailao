package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"golang.org/x/sync/errgroup"
)

// A private read model shared by the overview and the activity calendar.
// Neither the source fingerprint nor platform details belong in trend responses.
type sourcesUserDay struct {
	TrendDataPoint
	DurationSum     float64
	DurationCount   int64
	ByPlatform      []PlatformDashboardStats
	SourceSignature string
	Revision        int64
	PlatformSources []sourcesDashboardPlatformSource
}

type sourcesDashboardPlatformSource struct {
	GroupID   int64  `json:"g"`
	AccountID int64  `json:"a"`
	Platform  string `json:"p"`
}

// ProvideUsageLogRepository confines the dashboard optimization to the main
// PostgreSQL pool. Transaction-scoped and alternate stores retain their own view.
func ProvideUsageLogRepository(client *ent.Client, db *sql.DB, rdb *redis.Client, cfg *config.Config) service.UsageLogRepository {
	repo := newUsageLogRepositoryWithSQL(client, db)
	if db != nil && isPostgresDriver(db) && cfg != nil && cfg.DashboardAgg.Enabled {
		if !cfg.Dashboard.Enabled {
			rdb = nil
		}
		repo.userDashboard = newSourcesDashboardCache(rdb, repo.validateSourcesUserHistory)
		repo.userDashboard.keyPrefix = cfg.Dashboard.KeyPrefix
	}
	return repo
}

// The two requests from the dashboard use exactly the same pair of cache keys.
// Keep the boundaries half-open, including across DST and site date changes.
func (r *usageLogRepository) sourcesDashboardDays(ctx context.Context, userID int64, today time.Time) ([]sourcesUserDay, error) {
	zone := sourcesDashboardZone()
	var history, current []sourcesUserDay
	group, ctx := errgroup.WithContext(ctx)
	load := func(start, end time.Time, target *[]sourcesUserDay) func() error {
		return func() error {
			days, err := r.userDashboard.load(ctx, userID, zone, start, end, func(ctx context.Context) ([]sourcesUserDay, error) {
				return r.readSourcesUserDays(ctx, userID, start, end)
			})
			if err == nil {
				*target = days
			}
			return err
		}
	}
	group.Go(load(time.Time{}, today, &history))
	group.Go(load(today, time.Time{}, &current))
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return append(history[:len(history):len(history)], current...), nil
}

// Recheck a closed period against the existing (user_id, created_at) index.
// This also detects late writes and removals before the rollup job catches up.
func (r *usageLogRepository) validateSourcesUserHistory(ctx context.Context, userID int64, start, end time.Time, days []sourcesUserDay) (bool, error) {
	if !start.IsZero() || end.IsZero() {
		return false, nil
	}
	var count int64
	var signature big.Int
	var revision int64
	if len(days) > 0 {
		revision = days[0].Revision
	}
	seen := make(map[sourcesDashboardPlatformSource]struct{})
	for _, day := range days {
		var sum big.Int
		if _, ok := sum.SetString(day.SourceSignature, 10); !ok {
			return false, nil
		}
		signature.Add(&signature, &sum)
		count += day.Requests
		for _, source := range day.PlatformSources {
			seen[source] = struct{}{}
		}
	}
	sources := make([]sourcesDashboardPlatformSource, 0, len(seen))
	for source := range seen {
		sources = append(sources, source)
	}
	mappings, err := json.Marshal(sources)
	if err != nil {
		return false, err
	}
	// One index range and one batched mapping check, without grouping or
	// formatting each historical timestamp into a calendar day.
	var valid bool
	err = scanSingleRow(ctx, r.sql, `
        SELECT COUNT(*) = $3 AND COALESCE(`+sourcesUserDashboardSignatureSQL+`,0) = $4::numeric
          AND COALESCE((SELECT revision FROM sources_user_usage_backfill WHERE zone=$6),0) = $7
          AND NOT EXISTS (
            SELECT 1 FROM jsonb_to_recordset($5::jsonb) AS m(g bigint,a bigint,p text)
            LEFT JOIN groups g ON g.id=NULLIF(m.g,0)
            LEFT JOIN accounts a ON a.id=NULLIF(m.a,0)
            WHERE COALESCE(`+usageLogEffectivePlatformExpr+`, '') IS DISTINCT FROM m.p
          )
        FROM usage_logs WHERE user_id=$1 AND created_at < $2`,
		[]any{userID, end, count, signature.String(), string(mappings), sourcesDashboardZone(), revision}, &valid)
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
		// A pre-migration deployment can still serve uncached raw days.
		return false, nil
	}
	return valid, err
}

// Only use the shared all-history cache for the fixed activity calendar.
// Keep the existing SQL for arbitrary dates, filters and short pages.
func sourcesUserCalendar(f UsageLogFilters, start, end time.Time, granularity string, today time.Time) bool {
	if f.UserID <= 0 || granularity != "day" || f.APIKeyID != 0 || f.AccountID != 0 || f.GroupID != 0 ||
		f.RequestID != "" || f.Model != "" || f.Stream != nil || f.RequestType != nil || f.BillingType != nil ||
		f.BillingMode != "" || f.NativeCompactionV2 != nil || f.UpstreamModelMismatch != nil {
		return false
	}
	site := today.In(timezone.Location())
	localNoon := time.Date(site.Year(), site.Month(), site.Day(), 12, 0, 0, 0, site.Location())
	return start.Equal(service.GroupUsageTodayStart(localNoon.AddDate(0, 0, -729))) &&
		end.Equal(service.GroupUsageTodayStart(localNoon.AddDate(0, 0, 1)))
}

func (r *usageLogRepository) sourcesUserTrend(ctx context.Context, userID int64, start, end, today time.Time) ([]TrendDataPoint, error) {
	days, err := r.sourcesDashboardDays(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	from, to := service.GroupUsageDate(start), service.GroupUsageDate(end)
	rows := make([]TrendDataPoint, 0, min(len(days), 730))
	for _, day := range days {
		if day.Date >= from && day.Date < to {
			rows = append(rows, day.TrendDataPoint)
		}
	}
	return rows, nil
}

func (r *usageLogRepository) sourcesUserStats(ctx context.Context, userID int64) (*UserDashboardStats, error) {
	today := service.GroupUsageTodayStart(timezone.Now())
	days, err := r.sourcesDashboardDays(ctx, userID, today)
	if err != nil {
		return nil, err
	}
	stats := mergeSourcesUserDays(days, service.GroupUsageDate(today))
	// Keep key status and the rolling rate independent of the cached periods.
	if err := scanSingleRow(ctx, r.sql, `SELECT COUNT(*), COUNT(*) FILTER (WHERE status=$2)
        FROM api_keys WHERE user_id=$1 AND deleted_at IS NULL`, []any{userID, service.StatusActive},
		&stats.TotalAPIKeys, &stats.ActiveAPIKeys); err != nil {
		return nil, err
	}
	stats.Rpm, stats.Tpm, err = r.getPerformanceStats(ctx, userID)
	if err != nil {
		return nil, err
	}
	return stats, nil
}

func mergeSourcesUserDays(days []sourcesUserDay, today string) *UserDashboardStats {
	stats := &UserDashboardStats{}
	type platformSum struct {
		PlatformDashboardStats
		total, today decimal.Decimal
	}
	platforms := make(map[string]platformSum)
	var cost, actual, todayCost, todayActual decimal.Decimal
	var duration float64
	var count int64
	for _, d := range days {
		stats.TotalRequests += d.Requests
		stats.TotalInputTokens += d.InputTokens
		stats.TotalOutputTokens += d.OutputTokens
		stats.TotalCacheCreationTokens += d.CacheCreationTokens
		stats.TotalCacheReadTokens += d.CacheReadTokens
		stats.TotalTokens += d.TotalTokens
		cost = cost.Add(decimal.NewFromFloat(d.Cost))
		actual = actual.Add(decimal.NewFromFloat(d.ActualCost))
		duration += d.DurationSum
		count += d.DurationCount
		if d.Date >= today {
			stats.TodayRequests += d.Requests
			stats.TodayInputTokens += d.InputTokens
			stats.TodayOutputTokens += d.OutputTokens
			stats.TodayCacheCreationTokens += d.CacheCreationTokens
			stats.TodayCacheReadTokens += d.CacheReadTokens
			stats.TodayTokens += d.TotalTokens
			todayCost = todayCost.Add(decimal.NewFromFloat(d.Cost))
			todayActual = todayActual.Add(decimal.NewFromFloat(d.ActualCost))
		}
		for _, part := range d.ByPlatform {
			p := platforms[part.Platform]
			p.Platform = part.Platform
			p.TotalRequests += part.TotalRequests
			p.TotalTokens += part.TotalTokens
			p.total = p.total.Add(decimal.NewFromFloat(part.TotalActualCost))
			if d.Date >= today {
				p.TodayRequests += part.TotalRequests
				p.TodayTokens += part.TotalTokens
				p.today = p.today.Add(decimal.NewFromFloat(part.TotalActualCost))
			}
			platforms[part.Platform] = p
		}
	}
	stats.TotalCost, stats.TotalActualCost = cost.InexactFloat64(), actual.InexactFloat64()
	stats.TodayCost, stats.TodayActualCost = todayCost.InexactFloat64(), todayActual.InexactFloat64()
	if count > 0 {
		stats.AverageDurationMs = duration / float64(count)
	}
	for _, p := range platforms {
		p.TotalActualCost, p.TodayActualCost = p.total.InexactFloat64(), p.today.InexactFloat64()
		stats.ByPlatform = append(stats.ByPlatform, p.PlatformDashboardStats)
	}
	sort.Slice(stats.ByPlatform, func(i, j int) bool {
		a, b := stats.ByPlatform[i], stats.ByPlatform[j]
		if a.TotalActualCost == b.TotalActualCost {
			return a.Platform < b.Platform
		}
		return a.TotalActualCost > b.TotalActualCost
	})
	return stats
}
