package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/lib/pq"
)

type probePoint struct {
	ErrorCode    string    `json:"error_code,omitempty"`
	Reviewed     bool      `json:"reviewed,omitempty"`
	Status       string    `json:"status"`
	StartedAt    time.Time `json:"started_at"`
	Model        string    `json:"model"`
	FirstTokenMS *int64    `json:"first_token_ms"`
	DurationMS   *int64    `json:"duration_ms"`
}

type accountQualityRow struct {
	AccountQualityExclusion
	Metrics       *qualityMetricSnapshot `json:"metrics"`
	MetricsStatus string                 `json:"metrics_status,omitempty"`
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

const (
	qualityMetricFresh       = 30 * time.Second
	qualityMetricMaxAge      = 90 * time.Second
	qualityMetricPageTimeout = 6 * time.Second
	qualityMetricChunk       = 10
	qualityMetricCacheSize   = 4096
	qualityMetricConcurrency = 2
)

type qualityMetricSnapshot struct {
	AccountQualityMetrics
	AsOf  time.Time `json:"as_of"`
	Stale bool      `json:"stale,omitempty"`
}

type qualityMetricsEntry struct {
	snapshot *qualityMetricSnapshot
	status   string
	nextRead time.Time
}

// An overlapping page joins only reads it needs. Dropping the last waiter
// cancels the SQL too; rapid navigation cannot keep abandoned reads running.
type qualityMetricRead struct {
	ids     []int64
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
}

type qualityMetricCache struct {
	mu      sync.Mutex
	entries map[int64]qualityMetricsEntry
	pending map[int64]*qualityMetricRead
	slots   chan struct{}
	active  int
}

func (m *qualityMetricCache) get(ctx context.Context, db *sql.DB, ids []int64) (map[int64]qualityMetricsEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.entries == nil {
		m.entries = make(map[int64]qualityMetricsEntry)
		m.pending = make(map[int64]*qualityMetricRead)
		m.slots = make(chan struct{}, qualityMetricConcurrency)
	}
	now := time.Now()
	waiting := make(map[*qualityMetricRead]bool)
	var missing []int64
	for _, id := range ids {
		if now.Before(m.entries[id].nextRead) {
			continue
		}
		if r := m.pending[id]; r != nil {
			waiting[r] = true
		} else {
			missing = append(missing, id)
		}
	}
	// At most one short queue behind the two running queries. Leave capacity
	// failures uncached so a subsequent page can use a newly released slot.
	if len(missing) > 0 && m.active < 2*qualityMetricConcurrency {
		load, cancel := context.WithTimeout(context.WithoutCancel(ctx), qualityMetricPageTimeout)
		r := &qualityMetricRead{ids: missing, done: make(chan struct{}), cancel: cancel}
		for _, id := range missing {
			m.pending[id] = r
		}
		waiting[r] = true
		m.active++
		go m.load(load, db, r)
	}
	for r := range waiting {
		r.waiters++
	}
	m.mu.Unlock()

	for r := range waiting {
		select {
		case <-r.done:
		case <-ctx.Done():
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for r := range waiting {
		r.waiters--
		if r.waiters == 0 {
			r.cancel()
			m.detach(r)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make(map[int64]qualityMetricsEntry, len(ids))
	for _, id := range ids {
		entry := m.entries[id]
		if !now.Before(entry.nextRead) {
			entry.status = "busy"
		}
		out[id] = entry
	}
	return out, nil
}

func (m *qualityMetricCache) detach(r *qualityMetricRead) {
	for _, id := range r.ids {
		if m.pending[id] == r {
			delete(m.pending, id)
		}
	}
}

func (m *qualityMetricCache) load(ctx context.Context, db *sql.DB, r *qualityMetricRead) {
	defer func() {
		r.cancel()
		m.mu.Lock()
		m.detach(r)
		m.active--
		close(r.done)
		m.mu.Unlock()
	}()
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	case <-time.After(250 * time.Millisecond):
		return
	case <-ctx.Done():
		return
	}

	// Small sequential groups isolate failures without a query per account.
	// A single deadline covers all groups, including time waiting for a slot.
	for ids := range slices.Chunk(r.ids, qualityMetricChunk) {
		at := time.Now().UTC()
		var data map[int64]AccountQualityMetrics
		err := ctx.Err()
		if err == nil {
			data, err = queryAccountQualityMetrics(ctx, db, ids, at, accountQualityUsageLimit, accountQualityOpsLimit)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		m.mu.Lock()
		for _, id := range ids {
			if m.pending[id] != r {
				continue
			}
			entry := m.entries[id]
			switch v, ok := data[id]; {
			case err != nil:
				entry.status = qualityMetricFailure(err)
				entry.nextRead = time.Now().Add(3 * time.Second)
			case !ok:
				entry.status = "limit"
				entry.nextRead = at.Add(qualityMetricFresh)
			default:
				entry = qualityMetricsEntry{snapshot: &qualityMetricSnapshot{AccountQualityMetrics: v, AsOf: at},
					status: "ok", nextRead: at.Add(qualityMetricFresh)}
			}
			m.entries[id] = entry
			delete(m.pending, id)
		}
		m.trim()
		m.mu.Unlock()
	}
}

func qualityMetricFailure(err error) string {
	var pg *pq.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &pg) && (pg.Code == "57014" || pg.Code == "55P03")) {
		return "timeout"
	}
	return "error"
}

// Evict the oldest quarter under pressure, not every page on a cache miss.
func (m *qualityMetricCache) trim() {
	if len(m.entries) <= qualityMetricCacheSize {
		return
	}
	ids := make([]int64, 0, len(m.entries))
	for id := range m.entries {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(i, j int64) int { return m.entries[i].nextRead.Compare(m.entries[j].nextRead) })
	for _, id := range ids[:len(ids)-qualityMetricCacheSize*3/4] {
		delete(m.entries, id)
	}
}

func validateQualityIDs(ids []int64) error {
	if len(ids) < 1 || len(ids) > accountQualityPageLimit {
		return errProbeInvalid
	}
	for _, id := range ids {
		if id <= 0 {
			return errProbeInvalid
		}
	}
	return nil
}

// The account list reads only status and timing summaries. In particular,
// never include the question, expected answer, output or provider credentials.
func (s *AccountQualityService) Batch(ctx context.Context, ids []int64, includeMetrics bool) (*AccountQualityBatch, error) {
	if err := validateQualityIDs(ids); err != nil {
		return nil, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	excluded, err := ReadAccountQualityExclusions(probeCtx, s.db, ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(probeCtx, `SELECT a.id,
      COALESCE(p.enabled,false),COALESCE(p.paused_reason,''),p.next_run_at,
      COALESCE(p.guard_enabled,false),COALESCE(p.isolated,false),COALESCE(p.wrong_streak,0),COALESCE(p.correct_streak,0),
      r.status,r.started_at,r.model,r.first_token_ms,r.duration_ms,r.reviewed_at IS NOT NULL,
      CASE WHEN r.error_code IN ('timeout','upstream_408','upstream_504') THEN r.error_code ELSE '' END
      FROM accounts a LEFT JOIN sources_account_probe_plans p ON p.account_id=a.id
      LEFT JOIN LATERAL (
        SELECT id,status,started_at,model,first_token_ms,duration_ms,reviewed_at,error_code FROM sources_account_probe_runs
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
			&row.WrongStreak, &row.CorrectStreak, &status, &started, &model, &point.FirstTokenMS, &point.DurationMS, &point.Reviewed, &point.ErrorCode)
		if err != nil {
			return nil, err
		}
		if result.Rows[id] == nil {
			row.Recent = make([]probePoint, 0, 5)
			row.AccountQualityExclusion = excluded[id]
			if !row.MetricsHidden {
				visible = append(visible, id)
			}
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
	if !includeMetrics {
		return result, nil
	}
	if err := s.populateMetrics(ctx, result, visible); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *AccountQualityService) populateMetrics(ctx context.Context, result *AccountQualityBatch, visible []int64) error {
	if len(visible) == 0 {
		return nil
	}
	values, err := s.metricCache.get(ctx, s.db, visible)
	if err != nil {
		return err
	}
	result.applyMetrics(values, time.Now().UTC())
	return nil
}

func (b *AccountQualityBatch) applyMetrics(values map[int64]qualityMetricsEntry, now time.Time) {
	b.AsOf = now
	for id, row := range b.Rows {
		if row.MetricsHidden {
			continue
		}
		entry := values[id]
		if entry.status == "" {
			entry.status = "error"
		}
		row.MetricsStatus = entry.status
		if entry.status != "ok" {
			b.MetricsUnavailable = true
		}
		// Neither retries nor repeated failures renew the measurement time.
		if entry.snapshot == nil || now.Sub(entry.snapshot.AsOf) >= qualityMetricMaxAge {
			continue
		}
		reading := *entry.snapshot
		reading.Stale = entry.status != "ok"
		row.Metrics = &reading
		if reading.AsOf.Before(b.AsOf) {
			b.AsOf = reading.AsOf
		}
	}
}

// Keep the wire format independent of probe fields, including future additions.
type accountMetricsRow struct {
	MetricsHidden bool                   `json:"metrics_hidden,omitempty"`
	Metrics       *qualityMetricSnapshot `json:"metrics"`
	MetricsStatus string                 `json:"metrics_status,omitempty"`
}

type AccountMetricsBatch struct {
	Rows               map[int64]accountMetricsRow `json:"rows"`
	AsOf               time.Time                   `json:"as_of"`
	MetricsUnavailable bool                        `json:"metrics_unavailable"`
}

// Recheck eligibility in one snapshot before any cache lookup. As in
// ReadAccountQualityExclusions, no active memberships means visible.
const accountMetricsVisibilitySQL = `SELECT a.id,
    CASE WHEN cardinality(p.metrics_excluded_group_ids) = 0 THEN false
    ELSE COALESCE((
        SELECT bool_and(ag.group_id=ANY(p.metrics_excluded_group_ids))
        FROM account_groups ag
        JOIN groups g ON g.id=ag.group_id AND g.platform='openai' AND g.status='active' AND g.deleted_at IS NULL
        WHERE ag.account_id=a.id
    ), false) END
    FROM accounts a CROSS JOIN sources_account_quality_visibility p
    WHERE p.singleton AND a.id=ANY($1) AND a.platform='openai' AND a.deleted_at IS NULL
    ORDER BY a.id`

func (s *AccountQualityService) MetricsBatch(ctx context.Context, ids []int64) (*AccountMetricsBatch, error) {
	if err := validateQualityIDs(ids); err != nil {
		return nil, err
	}
	readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	rows, err := s.db.QueryContext(readCtx, accountMetricsVisibilitySQL, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	batch := &AccountQualityBatch{Rows: make(map[int64]*accountQualityRow, len(ids)), AsOf: time.Now().UTC()}
	visible := make([]int64, 0, len(ids))
	for rows.Next() {
		var id int64
		var row accountQualityRow
		if err := rows.Scan(&id, &row.MetricsHidden); err != nil {
			return nil, err
		}
		batch.Rows[id] = &row
		if !row.MetricsHidden {
			visible = append(visible, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.populateMetrics(ctx, batch, visible); err != nil {
		return nil, err
	}
	result := &AccountMetricsBatch{Rows: make(map[int64]accountMetricsRow, len(batch.Rows)), AsOf: batch.AsOf, MetricsUnavailable: batch.MetricsUnavailable}
	for id, row := range batch.Rows {
		result.Rows[id] = accountMetricsRow{MetricsHidden: row.MetricsHidden, Metrics: row.Metrics, MetricsStatus: row.MetricsStatus}
	}
	return result, nil
}
