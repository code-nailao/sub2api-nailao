package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"
)

const (
	smartRouteMinSamples   = 20
	smartRouteQualityLimit = 8192
	smartRouteRefresh      = 2 * time.Minute
	smartRouteMaxAge       = 5 * time.Minute
	smartRouteRetry        = 30 * time.Second
	smartRouteQueryTimeout = 5 * time.Second
	smartRouteMaxLag       = 10 * time.Minute // Two missed ticks at the longest V2 interval.
)

// Precompute the monitor portion once per snapshot. A missing signal is neutral,
// including when an entire group has too few observations.
type smartRouteQuality struct {
	signal, penalty float64
	failing         bool
}

func (r *SmartRouteRanker) qualityFor(key smartRouteKey, now time.Time) smartRouteQuality {
	if now.Before(r.expiresAt) {
		if q, ok := r.quality[key]; ok {
			return q
		}
		if q, ok := r.quality[smartRouteKey{groupID: key.groupID}]; ok {
			return q
		}
	}
	return smartRouteQuality{signal: 0.25, penalty: 1}
}

// Called under r.mu. One shared refresh, independent of the initiating request's
// lifetime, even if many keys concurrently encounter a cold or disabled monitor.
func (r *SmartRouteRanker) refreshIfDue(now time.Time) {
	if r.monitor == nil || r.monitor.repo == nil || r.refreshing || now.Before(r.refreshAt) {
		return
	}
	r.refreshing = true
	go r.refreshQuality()
}

func (r *SmartRouteRanker) refreshQuality() {
	var snapshot map[smartRouteKey]smartRouteQuality
	defer func() {
		if recover() != nil {
			slog.Warn("smart routing monitor refresh panicked")
			snapshot = nil
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		now := time.Now()
		r.refreshing = false
		if snapshot == nil {
			// Transient errors can reuse the previous snapshot only until expiry.
			r.refreshAt = now.Add(smartRouteRetry)
			return
		}
		r.quality = snapshot
		r.refreshAt = now.Add(smartRouteRefresh)
		r.expiresAt = now.Add(smartRouteMaxAge)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), smartRouteQueryTimeout)
	defer cancel()
	// Matrix checks the V2 configuration. The aggregator also checks the site
	// switch and mode, so do not keep refreshing paused V2 statistics.
	if settings := r.monitor.settings; settings != nil && !settings.GetChannelMonitorRuntime(ctx).PassiveAggregationAllowed() {
		snapshot = map[smartRouteKey]smartRouteQuality{}
		return
	}
	// Match Matrix's fixed rollup boundaries, including the current live bucket.
	const bucket = 5 * time.Minute
	end := time.Now().UTC().Truncate(bucket).Add(bucket)
	filter := ChannelMonitorV2Filter{Start: end.Add(-time.Hour), End: end, Bucket: bucket}
	// The internal view retains sample counts. No matrix data leaves this service.
	matrix, err := r.monitor.Matrix(ctx, filter, ChannelMonitorV2GroupByPlatformGroupModel, true)
	if errors.Is(err, ErrChannelMonitorDisabled) {
		snapshot = map[smartRouteKey]smartRouteQuality{}
		return
	}
	if err != nil || matrix == nil || ctx.Err() != nil {
		return
	}
	if through := matrix.Coverage.DataThrough; !through.IsZero() && time.Since(through) > smartRouteMaxLag {
		snapshot = map[smartRouteKey]smartRouteQuality{}
		return
	}
	snapshot = smartRouteSnapshot(matrix.Items)
	if ctx.Err() != nil {
		snapshot = nil
	}
}

type smartRouteTotals struct {
	requests, successes   float64
	cacheWeight, cacheSum float64
	ttftWeight, ttftSum   float64
}

// Combine duplicate platform rows and keep a group-wide fallback for models
// without enough history. Matrix buckets and raw names are never retained.
func smartRouteSnapshot(rows []ChannelMonitorV2MatrixRow) map[smartRouteKey]smartRouteQuality {
	totals := make(map[smartRouteKey]smartRouteTotals)
	for i := range rows {
		row := &rows[i]
		m := &row.Metrics
		if row.GroupID == nil || *row.GroupID <= 0 || m.RequestCount <= 0 || !(m.SuccessRate >= 0 && m.SuccessRate <= 1) {
			continue
		}
		key := smartRouteKey{groupID: *row.GroupID}
		smartRouteAccumulate(totals, key, m)
		if model := strings.TrimSpace(row.Model); model != "" && model != ChannelMonitorV2OtherModel {
			key.model = smartRouteModel(model)
			smartRouteAccumulate(totals, key, m)
		}
	}
	snapshot := make(map[smartRouteKey]smartRouteQuality)
	for key, t := range totals {
		if t.requests < smartRouteMinSamples {
			continue
		}
		success := t.successes / t.requests
		cache, speed := 0.5, 0.5
		if t.cacheWeight > 0 {
			cache = t.cacheSum / t.cacheWeight
		}
		if t.ttftWeight >= smartRouteMinSamples {
			speed = math.Max(0, 1-t.ttftSum/t.ttftWeight/5000)
		}
		q := smartRouteQuality{
			signal:  0.30*success + 0.12*cache + 0.08*speed,
			penalty: 1,
			failing: success < 0.50,
		}
		if success < 0.75 {
			q.penalty = math.Pow(success/0.75, 1.5)
		}
		snapshot[key] = q
	}
	return snapshot
}

func smartRouteAccumulate(totals map[smartRouteKey]smartRouteTotals, key smartRouteKey, m *ChannelMonitorV2Metric) {
	t, ok := totals[key]
	if !ok && len(totals) >= smartRouteQualityLimit {
		return
	}
	n := float64(m.RequestCount)
	t.requests += n
	t.successes += n * m.SuccessRate
	if m.CacheRateDenominator > 0 && m.CacheRate >= 0 && m.CacheRate <= 1 {
		weight := float64(m.CacheRateDenominator)
		t.cacheWeight += weight
		t.cacheSum += weight * m.CacheRate
	}
	// A weighted estimate of model percentiles is sufficient for ranking.
	latency := m.TTFT
	var ms float64
	if latency.P50Ms != nil && *latency.P50Ms > 0 {
		ms = float64(*latency.P50Ms)
	}
	if latency.P95Ms != nil && *latency.P95Ms > 0 {
		tail := float64(*latency.P95Ms) / 3
		if ms > 0 {
			ms = (ms + tail) / 2
		} else {
			ms = tail
		}
	}
	if ms > 0 && latency.SampleCount > 0 {
		weight := float64(latency.SampleCount)
		t.ttftWeight += weight
		t.ttftSum += weight * ms
	}
	totals[key] = t
}
