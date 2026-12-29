package sourcesforecast

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

var errInvalidSample = fmt.Errorf("invalid forecast sample")

type Engine struct {
	db      *sql.DB
	cache   *redis.Client
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	cursor  atomic.Int64
	dropped atomic.Uint64
}

func New(db *sql.DB, cache *redis.Client) *Engine { return &Engine{db: db, cache: cache} }
func bucket(id, minute int64) string              { return fmt.Sprintf("sources:forecast:%d:%d", id, minute) }
func proof(id, minute int64) string               { return fmt.Sprintf("sources:forecast:proof:%d:%d", id, minute) }

// Lost events do not need a second, fallible queue to invalidate a forecast.
// The shared balance checkpoint below detects missing debits independently.
func (e *Engine) LostSamples() uint64 { return e.dropped.Load() }

func (e *Engine) MarkLoss() {
	n := e.dropped.Add(1)
	if n == 1 || n%128 == 0 {
		slog.Warn("balance forecast samples dropped", "total", n)
	}
}

var recordScript = redis.NewScript(`
if redis.call('SET',KEYS[1],1,'EX',3780,'NX') then
 redis.call('INCRBY',KEYS[2],ARGV[1])
 redis.call('EXPIRE',KEYS[2],3780)
 if #KEYS == 3 then redis.call('SET',KEYS[3],ARGV[2],'EX',3780) end
 return 1
end
return 0`)

// Record observes a synchronous, confirmed charge immediately after it was
// settled. Asynchronous workers must use the committed snapshot instead.
func (e *Engine) Record(ctx context.Context, id int64, key string, cost float64, at time.Time) error {
	if e.db == nil {
		return e.record(ctx, id, key, cost, "", "", at)
	}
	var settled, total decimal.Decimal
	if err := e.db.QueryRowContext(ctx, "SELECT balance+COALESCE(frozen_balance,0),total_recharged FROM users WHERE id=$1 AND deleted_at IS NULL", id).Scan(&settled, &total); err != nil {
		return err
	}
	return e.RecordCommitted(ctx, id, key, cost, settled, total, at)
}

// RecordSettled accepts a settled balance (including holds) when no recharge
// snapshot is available. Such samples only attest the observed endpoint.
func (e *Engine) RecordSettled(ctx context.Context, id int64, key string, cost, after float64, at time.Time) error {
	if math.IsNaN(after) || math.IsInf(after, 0) {
		return errInvalidSample
	}
	return e.record(ctx, id, key, cost, receiptKey(id, "post", decimal.NewFromFloat(after)), "", at)
}

// Credits and holds preserve settled - total. A debit changes it. Index the
// committed receipt by this exact position, so no callback can replace a
// different settlement just by arriving later or having a later timestamp.
func (e *Engine) RecordCommitted(ctx context.Context, id int64, key string, cost float64, settled, total decimal.Decimal, at time.Time) error {
	return e.record(ctx, id, key, cost, receiptKey(id, "net", settled.Sub(total)), total.String(), at)
}

func receiptKey(id int64, kind string, position decimal.Decimal) string {
	return fmt.Sprintf("sources:forecast:%s:%d:%x", kind, id, sha256.Sum256([]byte(position.String())))
}

func (e *Engine) record(ctx context.Context, id int64, key string, cost float64, position, total string, at time.Time) error {
	if id <= 0 || key == "" || cost <= 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
		return nil
	}
	amount := decimal.NewFromFloat(cost).Shift(8).Round(0)
	if amount.IsZero() {
		return nil
	}
	if !amount.BigInt().IsInt64() {
		return fmt.Errorf("forecast sample out of range")
	}
	receipt := fmt.Sprintf("sources:forecast:seen:%d:%x", id, sha256.Sum256([]byte(key)))
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	keys := []string{receipt, bucket(id, at.Unix()/60)}
	if position != "" {
		keys = append(keys, position)
	}
	return recordScript.Run(ctx, e.cache, keys, amount.IntPart(), fmt.Sprintf("%d:%s", at.UnixMicro(), total)).Err()
}

func (e *Engine) Save(ctx context.Context, id int64, p Preferences) error {
	if !p.Valid() {
		return fmt.Errorf("invalid forecast preferences")
	}
	_, err := e.db.ExecContext(ctx, `INSERT INTO sources_balance_forecast AS old(user_id,enabled,threshold_type,threshold)
 VALUES($1,$2,$3,$4) ON CONFLICT(user_id) DO UPDATE SET
 enabled=excluded.enabled,threshold_type=excluded.threshold_type,threshold=excluded.threshold,
 active_tier=CASE WHEN NOT excluded.enabled THEN NULL
   WHEN old.active_tier=0 AND (old.threshold_type<>excluded.threshold_type OR old.threshold<>excluded.threshold) THEN NULL
   ELSE old.active_tier END`, id, p.Enabled, p.Type, p.Threshold)
	return err
}

type debitOrder int

const (
	debitLast debitOrder = iota + 1
	creditLast
)

func parseReceipt(raw any) (time.Time, string) {
	s, _ := raw.(string)
	stamp, total, ok := strings.Cut(s, ":")
	us, err := strconv.ParseInt(stamp, 10, 64)
	if !ok || err != nil {
		return time.Time{}, ""
	}
	return time.UnixMicro(us).UTC(), total
}

func (r *reading) readReceipts(raw []any) {
	if at, value := parseReceipt(raw[0]); !at.IsZero() {
		total, err := decimal.NewFromString(value)
		if err != nil {
			return
		}
		r.debitAt = at
		switch total.Cmp(r.total) {
		case 0:
			r.order = debitLast
		case -1:
			r.order = creditLast
		}
		return
	}
	// A balance-only receipt at the final settled balance less *all* new
	// credits proves the debit preceded them. Other intermediate balances
	// cannot establish reverse order, even if they are the latest sample.
	if len(raw) > 2 {
		if at, _ := parseReceipt(raw[2]); !at.IsZero() {
			r.debitAt, r.order = at, creditLast
			return
		}
	}
	if at, _ := parseReceipt(raw[1]); !at.IsZero() {
		r.debitAt, r.order = at, debitLast
	}
}

var pinCheckpoint = redis.NewScript(`
local amount=redis.call('GET',KEYS[1])
if (amount or '0') ~= ARGV[1] then return 0 end
local checkpoint=redis.call('GET',KEYS[2])
if checkpoint and checkpoint ~= ARGV[2] then return 0 end
if not amount then redis.call('SET',KEYS[1],0,'EX',3780) end
if not checkpoint then redis.call('SET',KEYS[2],ARGV[2],'EX',3780) end
return 1`)

// Validate all 60 minute boundaries against observed balance + holds -
// recharges. This is only a consistency check: a balance delta alone never
// creates a charge. Missing evidence, eviction, dropped events, an untracked
// deduction or a concurrent out-of-order settlement all fail conservatively.
// The extra preceding minute prevents a cold start from certifying itself.
func (e *Engine) window(ctx context.Context, id int64, r *reading, now time.Time) ([60]int64, int, error) {
	var amounts [60]int64
	minute := now.Unix() / 60
	keys := make([]string, 0, 125)
	for i := range 61 {
		keys = append(keys, bucket(id, minute-int64(i)), proof(id, minute-int64(i)))
	}
	read, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	// One bounded cache read, independent of the number of settlements.
	settled := r.balance.Add(r.frozen)
	credit := r.total.Sub(r.observedTotal)
	receipts := []string{receiptKey(id, "net", r.net), receiptKey(id, "post", settled)}
	if credit.IsPositive() {
		receipts = append(receipts, receiptKey(id, "post", settled.Sub(credit)))
	}
	values, err := e.cache.MGet(read, append(keys, receipts...)...).Result()
	if err != nil {
		return amounts, 0, err
	}
	r.readReceipts(values[len(keys):])
	expected := r.net.Shift(8)
	coverage := 0
	for i := range 61 {
		raw, checkpoint := values[2*i], values[2*i+1]
		var n int64
		if raw != nil {
			n, err = strconv.ParseInt(fmt.Sprint(raw), 10, 64)
			if err != nil || n < 0 {
				return amounts, 0, errInvalidSample
			}
		}
		if i < 60 {
			amounts[i] = n
		}
		expected = expected.Add(decimal.NewFromInt(n))
		if i == 0 && checkpoint == nil {
			// Do not pin the opening balance while a previous, complete boundary
			// contradicts it. A delayed charge may reconcile in this same minute.
			if prior, ok := values[3].(string); ok && values[2] != nil {
				previous, err := strconv.ParseInt(fmt.Sprint(values[2]), 10, 64)
				if err != nil || previous < 0 {
					return amounts, 0, errInvalidSample
				}
				if expected.Add(decimal.NewFromInt(previous)).String() != prior {
					return amounts, 0, nil
				}
			}
			// Recheck the current bucket atomically. Do not replace a checkpoint
			// established by a concurrent reader or resurrect an evicted debit.
			pinned, err := pinCheckpoint.Run(read, e.cache, keys[:2], strconv.FormatInt(n, 10), expected.String()).Int()
			if err != nil || pinned != 1 {
				return amounts, 0, err
			}
			continue
		}
		if raw == nil || checkpoint == nil || checkpoint != expected.String() {
			break
		}
		coverage = i
	}
	return amounts, coverage, nil
}

const readState = `SELECT u.balance,COALESCE(u.frozen_balance,0),u.total_recharged,COALESCE(p.enabled,false),
 COALESCE(p.threshold_type,'fixed'),COALESCE(p.threshold,0),
 (u.balance+COALESCE(u.frozen_balance,0)-u.total_recharged),COALESCE(p.observed_total,u.total_recharged)
 FROM users u LEFT JOIN sources_balance_forecast p ON p.user_id=u.id
 WHERE u.id=$1 AND u.deleted_at IS NULL AND u.status='active'`

func (e *Engine) read(ctx context.Context, id int64, now time.Time, skipCache bool) (Forecast, reading, error) {
	f := Forecast{AsOf: now}
	var r reading
	err := e.db.QueryRowContext(ctx, readState, id).Scan(&r.balance, &r.frozen, &r.total, &f.Enabled, &f.Type, &r.threshold, &r.net, &r.observedTotal)
	if err != nil {
		return f, r, err
	}
	var amounts [60]int64
	if !skipCache {
		amounts, f.Coverage, err = e.window(ctx, id, &r, now)
	}
	if err == errInvalidSample {
		f.Coverage = 0
		err = nil
	}
	r.cacheDown = skipCache || err != nil
	f.project(r, amounts, !r.cacheDown)
	return f, r, nil
}

func (e *Engine) Status(ctx context.Context, id int64, now time.Time) (Forecast, error) {
	f, _, err := e.read(ctx, id, now, false)
	return f, err
}

// Re-check the current values before emitting a message. Never hold a
// database transaction open across a call to Redis, or lock the user row.
func (e *Engine) evaluate(ctx context.Context, id int64, now time.Time, skipCache bool) (bool, error) {
	// Use exactly the same microsecond timestamp for the alarm, event and
	// visibility comparisons. PostgreSQL rounds sub-microsecond fractions.
	now = now.UTC().Truncate(time.Microsecond)
	f, r, err := e.read(ctx, id, now, skipCache)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil || !f.Enabled {
		return false, err
	}
	unavailable := r.cacheDown
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return unavailable, err
	}
	defer func() { _ = tx.Rollback() }()
	var a alarm
	var low, eta sql.NullTime
	var initial, refill, changed, waiting, mixed bool
	var previous, since, expires, recheck sql.NullTime
	var visible sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT p.last_tier,p.last_low,p.last_eta,
 p.notice_balance IS NULL,
 (p.notice_balance IS NOT NULL AND (p.observed_total<>u.total_recharged OR
   u.balance+COALESCE(u.frozen_balance,0)>p.notice_balance+p.observed_frozen)),
 p.notice_balance+p.observed_frozen IS DISTINCT FROM u.balance+COALESCE(u.frozen_balance,0),
 p.await_debit,p.observed_at,p.await_since,p.active_tier,
 CASE WHEN p.eta_valid_until>clock_timestamp() THEN p.eta_valid_until END,p.recheck_low_at,
 COALESCE(u.total_recharged>p.observed_total AND
   u.balance+COALESCE(u.frozen_balance,0)<p.notice_balance+p.observed_frozen+u.total_recharged-p.observed_total,false)
 FROM sources_balance_forecast p JOIN users u ON u.id=p.user_id
 WHERE p.user_id=$1 AND p.enabled AND u.deleted_at IS NULL AND u.status='active'
 AND u.balance=$2 AND u.total_recharged=$3 AND p.threshold_type=$4 AND p.threshold=$5
 AND COALESCE(u.frozen_balance,0)=$6 AND p.observed_total=$7
 FOR UPDATE OF p`, id, r.balance, r.total, f.Type, r.threshold, r.frozen, r.observedTotal).
		Scan(&a.Tier, &low, &eta, &initial, &refill, &changed, &waiting, &previous, &since, &visible, &expires, &recheck, &mixed)
	if err == sql.ErrNoRows {
		return unavailable, nil
	}
	if err != nil {
		return unavailable, err
	}
	if previous.Valid && previous.Time.After(now) {
		return unavailable, nil
	}
	a.Low, a.ETA = low.Time, eta.Time
	oldVisible, oldWaiting, oldRecheck, oldSince := visible, waiting, recheck, since
	alreadyExhausted := a.Tier == exhausted
	if initial || refill {
		a.Tier = 0
		a.ETA = time.Time{}
		visible = sql.NullInt64{}
	}
	// A partially populated preference may lack an observation time.
	// Recover only a still-valid amount or exhaustion. The inbox also checks
	// the original delivery timestamp and visibility fence. Never revive ETA.
	if !initial && !previous.Valid && !refill {
		switch {
		case waiting && !changed:
			recheck = sql.NullTime{Time: now.Add(15 * time.Second), Valid: true}
		case alreadyExhausted && eta.Valid && f.Status == "exhausted":
			visible = sql.NullInt64{Int64: exhausted, Valid: true}
		case low.Valid && f.low && f.Status != "exhausted" && low.Time.After(eta.Time):
			visible = sql.NullInt64{Int64: 0, Valid: true}
		}
	}
	if refill {
		// Pure credits, including partial debt repayments, disarm the old
		// episode until another debit. Only mixed intervals need order evidence.
		waiting = true
		since, recheck = sql.NullTime{}, sql.NullTime{}
		if mixed {
			since = previous
			recheck = sql.NullTime{Time: now.Add(15 * time.Second), Valid: true}
		}
	} else if changed {
		// A new settled debit ends any previous order check. A hold or
		// release alone does not change the settled balance.
		waiting = false
		since, recheck = sql.NullTime{}, sql.NullTime{}
	}
	// The deadline releases amount delivery, not the receipt interval.
	// With await_debit=false, await_since alone keeps that interval open
	// across cache outages and restarts until order or a new balance is known.
	if waiting || since.Valid {
		receipt := (recheck.Valid || !waiting) && since.Valid && r.debitAt.After(since.Time) && !r.debitAt.After(now)
		switch {
		case receipt && r.order == creditLast:
			// Retire the fallback from the inbox without touching the original
			// delivery, its read receipt or the amount cooldown.
			waiting = true
			visible = sql.NullInt64{}
			since, recheck = sql.NullTime{}, sql.NullTime{}
		case receipt && r.order == debitLast:
			waiting = false
			since, recheck = sql.NullTime{}, sql.NullTime{}
		case f.Status == "exhausted" && (!alreadyExhausted || recheck.Valid):
			waiting = false
			recheck = sql.NullTime{}
		case recheck.Valid && !now.Before(recheck.Time) && f.low:
			f.Tier = 0 // Also applies to an upgrade without an interval start.
			waiting = false
			recheck = sql.NullTime{}
		}
		if waiting && f.Status == "exhausted" {
			a.Tier = exhausted
		}
		// A low amount is independently verifiable. Never upgrade it to a
		// time warning while this mixed interval still lacks order evidence.
		if !waiting && since.Valid {
			f.Tier = 0
		}
	}
	var tier int
	var send bool
	if !waiting {
		tier, send = a.evaluate(f)
	}
	if send {
		_, err = tx.ExecContext(ctx, `INSERT INTO sources_balance_alerts(user_id,tier,created_at) VALUES($1,$2,$3)`, id, tier, now)
		if err != nil {
			return unavailable, err
		}
		visible = sql.NullInt64{Int64: int64(tier), Valid: true}
	}
	// Deliveries and their high-water marks survive loss of confidence.
	// Only the current matching notice is shown. Never resurrect an old ETA.
	if visible.Valid {
		switch visible.Int64 {
		case 0:
			visible.Valid = f.low && f.Status != "exhausted"
		case exhausted:
			visible.Valid = f.Status == "exhausted"
		default:
			visible.Valid = f.Status == "ready" && int64(f.Tier) == visible.Int64 && (send || expires.Time.After(now))
		}
	}
	nextExpiry := sql.NullTime{}
	if visible.Valid && visible.Int64 > exhausted {
		nextExpiry = sql.NullTime{Time: now.Add(90 * time.Second), Valid: true}
	}
	// Refresh the liveness deadline without rewriting every idle preference.
	if !initial && !refill && !changed && !send && previous.Valid && visible == oldVisible &&
		oldWaiting == waiting && oldRecheck == recheck && oldSince == since && (!nextExpiry.Valid || expires.Time.After(now.Add(30*time.Second))) {
		if !r.debitAt.After(previous.Time) || r.debitAt.After(f.AsOf) {
			return unavailable, nil
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE sources_balance_forecast SET observed_total=$2,last_tier=$3,last_low=$4,last_eta=$5,
 notice_balance=$6,await_debit=$7,visible_from=CASE WHEN $8 THEN $9 ELSE COALESCE(visible_from,$5,$4,$9) END,
 observed_at=$9,observed_frozen=$10,await_since=$11,active_tier=$12,eta_valid_until=$13,recheck_low_at=$14 WHERE user_id=$1`,
		id, r.total, a.Tier, sql.NullTime{Time: a.Low, Valid: !a.Low.IsZero()}, sql.NullTime{Time: a.ETA, Valid: !a.ETA.IsZero()},
		r.balance, waiting, initial || refill, now, r.frozen, since, visible, nextExpiry, recheck)
	if err != nil {
		return unavailable, err
	}
	return unavailable, tx.Commit()
}

// Read the tail and, if needed, the head in the same statement. The two
// primary-key ranges are disjoint, even when the cursor row was deleted.
func (e *Engine) Tick(ctx context.Context, now time.Time) error {
	const budget = 1024
	rows, err := e.db.QueryContext(ctx, `SELECT user_id FROM (
  (SELECT user_id,0 AS wrapped FROM sources_balance_forecast WHERE enabled AND user_id>$1 ORDER BY user_id LIMIT $2)
  UNION ALL
  (SELECT user_id,1 AS wrapped FROM sources_balance_forecast WHERE enabled AND user_id<=$1 ORDER BY user_id LIMIT $2)
 ) AS page ORDER BY wrapped,user_id LIMIT $2`, e.cursor.Load(), budget)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, budget)
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	cacheDown := false
	for _, id := range ids {
		failed, err := e.evaluate(ctx, id, now, cacheDown)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e.cursor.Store(id)
		if err != nil {
			return err
		}
		cacheDown = cacheDown || failed
	}
	if len(ids) < budget {
		e.cursor.Store(0)
	}
	if cacheDown {
		slog.Warn("balance forecast cache unavailable; evaluated balance thresholds only")
	}
	return nil
}

func (e *Engine) Start() {
	if e.db == nil || e.cache == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				tick, done := context.WithTimeout(ctx, 12*time.Second)
				if err := e.Tick(tick, now.UTC()); err != nil && ctx.Err() == nil {
					slog.Warn("balance forecast temporarily unavailable")
				}
				if now.Minute() == 0 && now.Second() < 15 {
					_, _ = e.db.ExecContext(tick, `DELETE FROM sources_balance_alerts WHERE id IN
      (SELECT id FROM sources_balance_alerts WHERE created_at<now()-interval '30 days' ORDER BY created_at LIMIT 1000)`)
				}
				done()
			}
		}
	}()
}
func (e *Engine) Stop() {
	if e != nil && e.cancel != nil {
		e.cancel()
		e.wg.Wait()
	}
}
