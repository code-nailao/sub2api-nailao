package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/lib/pq"
)

const (
	probeDuePageSize      = 64
	probeScheduledWorkers = 3
	// A fast upstream rejection must not drain an entire fleet in a burst.
	probeStartSpacing = 100 * time.Millisecond
)

// Called by the existing background-only cron, never by the serving role or
// a dashboard read. Database claims fence manual runs and overlap on handoff.
func (s *AccountQualityService) tick(parent context.Context) {
	if !s.ticking.CompareAndSwap(false, true) {
		return
	}
	defer s.ticking.Store(false)
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	if err := s.runDue(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "account probe schedule scan unavailable")
	}
}

func (s *AccountQualityService) runDue(ctx context.Context) error {
	stale, err := s.db.QueryContext(ctx, `SELECT account_id FROM sources_account_probe_runs
        WHERE status='running' AND started_at < now()-interval '2 minutes' ORDER BY started_at LIMIT 64`)
	if err != nil {
		return err
	}
	var abandoned []int64
	for stale.Next() {
		var id int64
		if err := stale.Scan(&id); err != nil {
			_ = stale.Close()
			return err
		}
		abandoned = append(abandoned, id)
	}
	if err = stale.Close(); err != nil {
		return err
	}
	if err = stale.Err(); err != nil {
		return err
	}
	for _, id := range abandoned {
		if err := s.recoverProbe(ctx, id); err != nil && !errors.Is(err, errProbeInProgress) {
			return err
		}
	}
	// Keep a worker slot available to administrators. Keyset pagination
	// visits each due slot once, even if a competing manual claim or an
	// unavailable account prevents a row from advancing this tick.
	var cursor dueQualityProbe
	workers := make(chan struct{}, probeScheduledWorkers)
	var wg sync.WaitGroup
	defer wg.Wait()
	pace := time.NewTicker(probeStartSpacing)
	defer pace.Stop()
	for {
		page, err := s.duePage(ctx, cursor)
		if err != nil || len(page) == 0 {
			return err
		}
		for _, item := range page {
			if cursor.AccountID != 0 {
				select {
				case <-pace.C:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			select {
			case workers <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
			// Do not start a purchase without enough time to read and persist
			// the answer. Unclaimed rows remain first in line next minute.
			if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < probeTransportTimeout+10*time.Second {
				return nil
			}
			cursor = item
			wg.Go(func() {
				defer func() { <-workers }()
				err := s.scheduled(ctx, item)
				if err != nil && !errors.Is(err, errProbeCapacity) && !errors.Is(err, errProbeConflict) &&
					!errors.Is(err, errProbeInProgress) && !errors.Is(err, errProbeUnresolved) && ctx.Err() == nil {
					slog.WarnContext(ctx, "account probe schedule could not be processed")
				}
			})
		}
		if len(page) < probeDuePageSize {
			return nil
		}
	}
}

func (s *AccountQualityService) duePage(ctx context.Context, after dueQualityProbe) ([]dueQualityProbe, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT account_id,bank_id,model,revision,next_run_at,
		COALESCE(NULLIF(bank_ids,'{}'), ARRAY[bank_id]), COALESCE($4::timestamptz,now())
		FROM sources_account_probe_plans p
		WHERE enabled AND next_run_at<=COALESCE($4::timestamptz,now()) AND (next_run_at,account_id)>($1,$2)
		AND NOT EXISTS (SELECT 1 FROM sources_account_probe_runs r WHERE r.account_id=p.account_id
			AND (r.status='running' OR (r.status='unknown' AND r.reviewed_at IS NULL)))
		ORDER BY next_run_at,account_id LIMIT $3`, after.Next, after.AccountID, probeDuePageSize, after.scanAt)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var work []dueQualityProbe
	for rows.Next() {
		var item dueQualityProbe
		if err := rows.Scan(&item.AccountID, &item.BankID, &item.Model, &item.Revision, &item.Next, pq.Array(&item.BankIDs), &item.scanAt); err != nil {
			return nil, err
		}
		work = append(work, item)
	}
	return work, rows.Err()
}
