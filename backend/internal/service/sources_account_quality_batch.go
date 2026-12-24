package service

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/singleflight"
)

type probePoint struct {
	Reviewed     bool      `json:"reviewed,omitempty"`
	Status       string    `json:"status"`
	StartedAt    time.Time `json:"started_at"`
	Model        string    `json:"model"`
	FirstTokenMS *int64    `json:"first_token_ms"`
	DurationMS   *int64    `json:"duration_ms"`
}

type accountQualityRow struct {
	Metrics       *AccountQualityMetrics `json:"metrics"`
	Recent        []probePoint           `json:"recent"`
	Scheduled     bool                   `json:"scheduled"`
	PausedReason  string                 `json:"paused_reason"`
	NextRunAt     *time.Time             `json:"next_run_at"`
	GuardEnabled  bool                   `json:"guard_enabled"`
	Isolated      bool                   `json:"isolated"`
	WrongStreak   int                    `json:"wrong_streak"`
	CorrectStreak int                    `json:"correct_streak"`
}

type AccountQualityBatch struct {
	Rows               map[int64]*accountQualityRow `json:"rows"`
	AsOf               time.Time                    `json:"as_of"`
	MetricsUnavailable bool                         `json:"metrics_unavailable"`
}

type qualityMetricsEntry struct {
	at   time.Time
	rows map[int64]AccountQualityMetrics
}

type qualityMetricCache struct {
	mu      sync.Mutex
	entries map[string]qualityMetricsEntry
	active  int
	group   singleflight.Group
}

func (m *qualityMetricCache) get(ctx context.Context, db *sql.DB, ids []int64) (qualityMetricsEntry, error) {
	key := make([]byte, 0, len(ids)*8)
	for _, id := range ids {
		key = strconv.AppendInt(key, id, 10)
		key = append(key, ',')
	}
	k := string(key)
	// A changing page should not cancel the query for another administrator
	// viewing the same set. At most two short telemetry reads per process.
	ready := m.group.DoChan(k, func() (any, error) {
		now := time.Now().UTC()
		m.mu.Lock()
		if v, ok := m.entries[k]; ok && now.Sub(v.at) < 30*time.Second {
			m.mu.Unlock()
			return v, nil
		}
		if m.active >= 2 {
			m.mu.Unlock()
			return nil, errProbeCapacity
		}
		m.active++
		m.mu.Unlock()
		defer func() { m.mu.Lock(); m.active--; m.mu.Unlock() }()
		load, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		data, err := LoadAccountQualityMetrics(load, db, ids, now)
		if err != nil {
			return nil, err
		}
		value := qualityMetricsEntry{at: now, rows: data}
		m.mu.Lock()
		if len(m.entries) >= 64 || m.entries == nil {
			m.entries = make(map[string]qualityMetricsEntry)
		}
		m.entries[k] = value
		m.mu.Unlock()
		return value, nil
	})
	select {
	case <-ctx.Done():
		return qualityMetricsEntry{}, ctx.Err()
	case result := <-ready:
		if result.Err != nil {
			return qualityMetricsEntry{}, result.Err
		}
		entry, ok := result.Val.(qualityMetricsEntry)
		if !ok {
			return qualityMetricsEntry{}, errors.New("account quality: invalid metrics snapshot")
		}
		return entry, nil
	}
}

// The account list reads only status and timing summaries. In particular,
// never include the question, expected answer, output or provider credentials.
func (s *AccountQualityService) Batch(ctx context.Context, ids []int64, includeMetrics bool) (*AccountQualityBatch, error) {
	if len(ids) < 1 || len(ids) > 100 {
		return nil, errProbeInvalid
	}
	for _, id := range ids {
		if id <= 0 {
			return nil, errProbeInvalid
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,
      COALESCE(p.enabled,false),COALESCE(p.paused_reason,''),p.next_run_at,
      COALESCE(p.guard_enabled,false),COALESCE(p.isolated,false),COALESCE(p.wrong_streak,0),COALESCE(p.correct_streak,0),
      r.status,r.started_at,r.model,r.first_token_ms,r.duration_ms,r.reviewed_at IS NOT NULL
      FROM accounts a LEFT JOIN sources_account_probe_plans p ON p.account_id=a.id
      LEFT JOIN LATERAL (
        SELECT id,status,started_at,model,first_token_ms,duration_ms,reviewed_at FROM sources_account_probe_runs
        WHERE account_id=a.id ORDER BY id DESC LIMIT 5
      ) r ON true
      WHERE a.id=ANY($1) AND a.platform='openai' AND a.deleted_at IS NULL
      ORDER BY a.id,r.id DESC`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := &AccountQualityBatch{Rows: make(map[int64]*accountQualityRow), AsOf: time.Now().UTC()}
	visible := make([]int64, 0, len(ids))
	for rows.Next() {
		var id int64
		var row accountQualityRow
		var status, model *string
		var started *time.Time
		var point probePoint
		err = rows.Scan(&id, &row.Scheduled, &row.PausedReason, &row.NextRunAt, &row.GuardEnabled, &row.Isolated,
			&row.WrongStreak, &row.CorrectStreak, &status, &started, &model, &point.FirstTokenMS, &point.DurationMS, &point.Reviewed)
		if err != nil {
			return nil, err
		}
		if result.Rows[id] == nil {
			row.Recent = make([]probePoint, 0, 5)
			visible = append(visible, id)
			result.Rows[id] = &row
		}
		if status != nil && started != nil && model != nil {
			point.Status, point.StartedAt, point.Model = *status, *started, *model
			result.Rows[id].Recent = append(result.Rows[id].Recent, point)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !includeMetrics || len(visible) == 0 {
		return result, nil
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i] < visible[j] })
	values, err := s.metricCache.get(ctx, s.db, visible)
	if err != nil {
		result.MetricsUnavailable = true
		return result, nil
	}
	result.AsOf = values.at
	for id, m := range values.rows {
		if row := result.Rows[id]; row != nil {
			row.Metrics = &m
		}
	}
	return result, nil
}
